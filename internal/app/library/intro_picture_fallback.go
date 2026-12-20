package library

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"time"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// Picture-anchored intros: the season pass's fallback for the episodes its audio
// families did not serve. The title card says where the intro is
// (intro_picture_anchor.go); the audio the episodes share around it, compared at
// the alignment the card gives, says where it starts and ends; where the audio
// does not settle an edge, the pictures widen it as they do for audio intros.
//
// It costs nothing on a season the audio already serves: it only runs for the
// episodes left without an intro, and its keyframes are cached on disk.

// KeyframeThumbnailer decodes the keyframes of a file's first endSec seconds as
// 32x32 gray frames, with their presentation times.
type KeyframeThumbnailer interface {
	KeyframeThumbnails(ctx context.Context, filePath string, endSec float64) (ptsMs []int64, frames [][]byte, err error)
}

// SourcePictureAudio is the segment source of a picture-anchored intro.
const SourcePictureAudio = domainlibrary.IntroSourcePictureAudio

const (
	// cardWindowSec covers the latest intro start the season pass accepts (11 min)
	// plus a card's length.
	cardWindowSec = 690
	// cardAlgoVersion versions the cached card fingerprints.
	cardAlgoVersion int16 = 1
	// cardRefSeriesCap bounds the other series sampled for channel cards, and
	// cardRefEpisodesPer the episodes of each: a channel card is not in every
	// episode, so one episode a show often missed it. Extracted once, cached.
	cardRefSeriesCap   = 12
	cardRefEpisodesPer = 3
	// pictureAudioSearchMs is how far around the card the shared audio may set
	// the edges.
	pictureAudioSearchMs = 45_000
	// pictureAudioMinRunMs is the shortest shared audio that counts at the card's
	// alignment: the alignment is given, so a short match is no coincidence.
	pictureAudioMinRunMs = 2_000
	// pictureAudioSlackMs is how far the sound's alignment may sit from the
	// card's: a card's start is only known to a keyframe spacing.
	pictureAudioSlackMs = 4_000
)

// Outcome reasons of the fallback.
const (
	outcomePicture         = "picture"
	outcomePictureNoCard   = "picture_no_card"
	outcomePictureTooShort = "picture_too_short"
)

// WithKeyframeThumbnailer enables the picture-anchored fallback.
func (s *IntroDetectionService) WithKeyframeThumbnailer(k KeyframeThumbnailer) *IntroDetectionService {
	s.keyframeThumbs = k
	return s
}

// WithCardFingerprintCache keeps the card fingerprints between passes.
func (s *IntroDetectionService) WithCardFingerprintCache(c domainlibrary.IntroCardFingerprintCacheRepository) *IntroDetectionService {
	s.cardCache = c
	return s
}

// cardRefCache holds the other series' sampled keyframes, by series id.
type cardRefCache struct {
	mu     sync.Mutex
	series map[string][]cardFrames
	built  bool
}

// cardFramesFor returns an episode's card frames, from the cache when it still
// matches the file, else decoded and cached.
func (s *IntroDetectionService) cardFramesFor(ctx context.Context, item *domainlibrary.MediaItem) (cardFrames, bool) {
	if item == nil || item.File == nil || item.File.Path == "" || s.keyframeThumbs == nil {
		return cardFrames{}, false
	}
	id := string(item.ID)
	if s.cardCache != nil {
		if e, err := s.cardCache.Get(ctx, id); err == nil && e != nil &&
			e.FileFingerprint == item.File.Fingerprint && e.AlgoVersion == cardAlgoVersion && e.WindowSec == cardWindowSec && len(e.PtsMs) > 0 {
			cf := cardFrames{ptsMs: e.PtsMs, hashes: e.Hashes, informative: make([]bool, len(e.Std))}
			for i, v := range e.Std {
				cf.informative[i] = float64(v) >= cardMinStd
			}
			return cf, true
		}
	}
	start := time.Now()
	pts, frames, err := s.keyframeThumbs.KeyframeThumbnails(ctx, item.File.Path, cardWindowSec)
	if err != nil || len(frames) == 0 {
		slog.InfoContext(ctx, "intro_detection: card keyframes unavailable", slog.String("media_id", id), slog.Any("err", err))
		return cardFrames{}, false
	}
	n := min(len(pts), len(frames))
	cf := cardFrames{ptsMs: make([]int64, 0, n), hashes: make([]uint64, 0, n), informative: make([]bool, 0, n)}
	stds := make([]uint8, 0, n)
	for i := range n {
		h, std := cardHash(frames[i])
		cf.ptsMs = append(cf.ptsMs, pts[i])
		cf.hashes = append(cf.hashes, h)
		cf.informative = append(cf.informative, std >= cardMinStd)
		stds = append(stds, uint8(min(255, std)))
	}
	slog.InfoContext(ctx, "intro_detection: card keyframes decoded", slog.String("media_id", id),
		slog.Int("keyframes", n), slog.Duration("took", time.Since(start)))
	if s.cardCache != nil && item.File.Fingerprint != "" {
		if err := s.cardCache.Upsert(ctx, &domainlibrary.IntroCardFingerprintCacheEntry{
			MediaItemID: id, FileFingerprint: item.File.Fingerprint, WindowSec: cardWindowSec, AlgoVersion: cardAlgoVersion,
			PtsMs: cf.ptsMs, Hashes: cf.hashes, Std: stds,
		}); err != nil {
			slog.WarnContext(ctx, "intro_detection: card cache write failed", slog.String("media_id", id), slog.Any("err", err))
		}
	}
	return cf, true
}

// cardReferenceFor returns the sampled keyframes of the series other than
// seriesID.
func (s *IntroDetectionService) cardReferenceFor(ctx context.Context, seriesID string) cardReference {
	c := &s.cardRefs
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.built {
		c.series = map[string][]cardFrames{}
		for sid, eps := range s.cardReferenceEpisodes(ctx) {
			for _, ep := range eps {
				if cf, ok := s.cardFramesFor(ctx, ep); ok {
					c.series[sid] = append(c.series[sid], cf)
				}
			}
		}
		c.built = true
	}
	out := make(cardReference, len(c.series))
	for sid, eps := range c.series {
		if sid != seriesID {
			out[sid] = eps
		}
	}
	return out
}

// cardReferenceEpisodes picks cardRefEpisodesPer episodes of the first season
// of up to cardRefSeriesCap+1 series of the library (one more, in case the
// season's own series is among them), in id order so the sample is the same
// from one pass to the next.
func (s *IntroDetectionService) cardReferenceEpisodes(ctx context.Context) map[string][]*domainlibrary.MediaItem {
	if s.cardRefEpisodes != nil {
		return s.cardRefEpisodes(ctx)
	}
	seriesType, seasonType, episodeType := string(domainlibrary.Series), string(domainlibrary.Season), string(domainlibrary.Episode)
	out := map[string][]*domainlibrary.MediaItem{}
	series, err := s.mediaItems.List(ctx, domainlibrary.ListMediaItemsFilter{Type: &seriesType, KeysetByID: true, Limit: 200})
	if err != nil {
		return out
	}
	for _, sr := range series {
		if len(out) > cardRefSeriesCap {
			break
		}
		sid := string(sr.ID)
		seasons, err := s.mediaItems.List(ctx, domainlibrary.ListMediaItemsFilter{ParentID: &sid, Type: &seasonType, Limit: 1})
		if err != nil || len(seasons) == 0 {
			continue
		}
		pid := string(seasons[0].ID)
		eps, err := s.mediaItems.List(ctx, domainlibrary.ListMediaItemsFilter{ParentID: &pid, Type: &episodeType, Limit: cardRefEpisodesPer})
		if err != nil {
			continue
		}
		for _, ep := range eps {
			if ep.File != nil && ep.File.Path != "" {
				out[sid] = append(out[sid], ep)
			}
		}
	}
	return out
}

// servePictureAnchored adds a hint to out for each candidate the audio families
// left unserved whose title card the season agrees on, and records why the
// others were not.
func (s *IntroDetectionService) servePictureAnchored(ctx context.Context, cfg introConfig, parentID string, candidates []*domainlibrary.MediaItem, eps []episodeFP, paths map[string]string, out map[string]domainlibrary.MediaSegment, drops map[string]string) {
	if s.keyframeThumbs == nil || len(candidates) < cardMinVotes+1 {
		return
	}
	var targets []string
	for _, ep := range candidates {
		if _, served := out[string(ep.ID)]; !served {
			targets = append(targets, string(ep.ID))
		}
	}
	if len(targets) == 0 {
		return
	}
	seriesID := ""
	if season, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(parentID)); err == nil && season != nil {
		seriesID = season.ParentID
	}
	start := time.Now()
	frames := make(map[string]cardFrames, len(candidates))
	for _, ep := range candidates {
		if ctx.Err() != nil {
			return
		}
		if cf, ok := s.cardFramesFor(ctx, ep); ok {
			frames[string(ep.ID)] = cf
		}
	}
	ref := s.cardReferenceFor(ctx, seriesID)
	anchors := pictureAnchors(frames, targets, ref, cardWindowSec*1000, cfg.MaxIntroStartMs)

	bounds, settled := pictureAudioBounds(eps, anchors)
	hints := make(map[string]domainlibrary.MediaSegment, len(bounds))
	var widen []string
	for id, b := range bounds {
		hints[id] = domainlibrary.MediaSegment{Type: "intro", StartMs: b[0], EndMs: b[1], Source: SourcePictureAudio, Confidence: 0.85}
		if !settled[id] {
			widen = append(widen, id)
		}
	}
	switch {
	case len(widen) > 1:
		sort.Strings(widen)
		// the pictures only widen here: the card already vouched for the window
		s.widenHintsByFrames(ctx, widen, paths, hints, false, false)
	case len(widen) == 1:
		s.widenLoneAnchor(ctx, widen[0], anchors[widen[0]], paths, hints)
	}
	served := 0
	for _, id := range targets {
		h, ok := hints[id]
		if ok {
			slog.DebugContext(ctx, "intro_detection: picture anchored episode",
				slog.String("media_id", id),
				slog.Int64("card_start_ms", anchors[id].startMs), slog.Int64("card_end_ms", anchors[id].endMs),
				slog.Int("votes", anchors[id].votes),
				slog.Int64("audio_start_ms", bounds[id][0]), slog.Int64("audio_end_ms", bounds[id][1]),
				slog.Int64("start_ms", h.StartMs), slog.Int64("end_ms", h.EndMs))
		}
		switch {
		case !ok:
			if _, had := drops[id]; !had {
				drops[id] = outcomePictureNoCard
			}
		case h.EndMs-h.StartMs < domainlibrary.MinPictureAudioIntroMs:
			drops[id] = outcomePictureTooShort
		default:
			out[id] = h
			delete(drops, id)
			served++
		}
	}
	slog.InfoContext(ctx, "intro_detection: picture anchored pass",
		slog.String("parent_id", parentID),
		slog.Int("targets", len(targets)),
		slog.Int("keyframed", len(frames)),
		slog.Int("reference_series", len(ref)),
		slog.Int("anchors", len(anchors)),
		slog.Int("served", served),
		slog.Duration("took", time.Since(start)))
}

// loneAnchorRefs bounds the episodes a lone anchor is widened against.
const loneAnchorRefs = 2

// widenLoneAnchor widens the only anchored episode's hint by the pictures of the
// episodes that agreed on its card, at the place the card sits in each of them:
// those episodes have an intro of their own (or none), so no hint of theirs lines
// up with this one.
func (s *IntroDetectionService) widenLoneAnchor(ctx context.Context, id string, a cardAnchor, paths map[string]string, hints map[string]domainlibrary.MediaSegment) {
	h, ok := hints[id]
	if !ok || len(a.voters) == 0 {
		return
	}
	voters := make([]string, 0, len(a.voters))
	for o := range a.voters {
		if paths[o] != "" {
			voters = append(voters, o)
		}
	}
	sort.Strings(voters)
	voters = voters[:min(len(voters), loneAnchorRefs)]
	order := append([]string{id}, voters...)
	aligned := map[string]domainlibrary.MediaSegment{id: h}
	for _, o := range voters {
		aligned[o] = domainlibrary.MediaSegment{Type: h.Type, StartMs: max(0, h.StartMs+a.voters[o]), EndMs: h.EndMs + a.voters[o]}
	}
	s.widenHintsByFrames(ctx, order, paths, aligned, false, false)
	hints[id] = aligned[id]
}

// pictureAudioBounds widens each anchor to the audio the other anchored episodes
// share with it at the alignment their cards give. An edge moves only where most
// of them agree (agreedEdge), within pictureAudioSearchMs of the card. settled
// reports whether the audio moved both edges.
func pictureAudioBounds(eps []episodeFP, anchors map[string]cardAnchor) (map[string][2]int64, map[string]bool) {
	byID := make(map[string][]uint32, len(eps))
	for _, ep := range eps {
		byID[ep.id] = ep.fp
	}
	ids := make([]string, 0, len(anchors))
	for id := range anchors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	bounds := make(map[string][2]int64, len(anchors))
	settled := make(map[string]bool, len(anchors))
	gap := msToFrames(int64(seedExtendGapSec * 1000))
	minRun := msToFrames(pictureAudioMinRunMs)
	slack := msToFrames(pictureAudioSlackMs)
	for _, id := range ids {
		a := [2]int64{anchors[id].startMs, anchors[id].endMs}
		bounds[id] = a
		self := byID[id]
		if len(self) == 0 {
			continue
		}
		s0, e0 := msToFrames(a[0]), msToFrames(a[1])
		lo := max(0, msToFrames(a[0]-pictureAudioSearchMs))
		hi := min(len(self), msToFrames(a[1]+pictureAudioSearchMs))
		if hi <= lo {
			continue
		}
		var earlier, later []int
		compared := 0
		for _, o := range ids {
			if o == id || len(byID[o]) == 0 {
				continue
			}
			compared++
			// other index = own index + off, searched around the cards' alignment
			off0 := msToFrames(anchors[o].startMs) - s0
			s, e := 0, 0
			for off := off0 - slack; off <= off0+slack; off++ {
				rs, re := gapRunAtShift(self[lo:hi], byID[o], lo+off, seedExtendMaxBits, gap)
				if re-rs > e-s {
					s, e = rs, re
				}
			}
			s, e = s+lo, e+lo
			if e-s < minRun || s >= e0 || e <= s0 {
				continue
			}
			if s < s0 {
				earlier = append(earlier, s)
			}
			if e > e0 {
				later = append(later, e)
			}
		}
		ns, ne := agreedEdge(earlier, compared, s0), agreedEdge(later, compared, e0)
		b := a // an edge the audio did not move keeps the card's own time
		if ns != s0 {
			b[0] = min(a[0], framesToMs(ns))
		}
		if ne != e0 {
			b[1] = max(a[1], framesToMs(ne))
		}
		bounds[id] = b
		settled[id] = ns != s0 && ne != e0
	}
	return bounds, settled
}
