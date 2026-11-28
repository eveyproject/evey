package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
)

// Naming the RIGHT audio rendition of an on-demand plan.
//
// The plan's renditions are numbered positionally among the tracks IT kept, and
// it keeps only what it can package - so `audioTrack + 1` is correct only when
// every source audio track survives. It usually does; when it does not, the
// arithmetic does not 404, it silently addresses ANOTHER LANGUAGE.
//
// Prod, 2026-09-09, a 4-track release (TrueHD Atmos 7.1 eng, [VFF] AC3, [VFQ]
// AC3, AC3 eng): the plan published three renditions,
//
//	#EXT-X-MEDIA:...,NAME="[VFF] AC3 5.1",LANGUAGE="fre",URI="od_audio1.m3u8"
//	#EXT-X-MEDIA:...,NAME="[VFQ] AC3 5.1",LANGUAGE="fre",URI="od_audio2.m3u8"
//	#EXT-X-MEDIA:...,NAME="AC3 5.1",URI="od_audio3.m3u8"
//
// so picking the VFQ (audioTrack=2) played od_audio3 - the English track. The
// viewer heard English with "VFQ" ticked in the UI, and nothing anywhere said so.
//
// The fix is to stop deriving the number and READ the plan's own master, which
// publishes NAME and LANGUAGE per rendition. Matching is positional against the
// source's audio tracks, using those attributes as the evidence that a given
// source track did survive into the plan.
//
// This deliberately does NOT decide anything about which tracks a plan should
// carry: a track the plan drops is still served, by the ffmpeg copy or AAC
// rendition, exactly as before. Only the NAMING is corrected.

var extXMediaAudio = regexp.MustCompile(`(?m)^#EXT-X-MEDIA:TYPE=AUDIO,(.*)$`)

// planAudioRendition is one #EXT-X-MEDIA:TYPE=AUDIO entry of a plan's master.
type planAudioRendition struct {
	name string
	lang string
	uri  string
	// track is the number the file gives the track (X-MKVGO-TRACK), 0 when
	// the packager did not publish one: file track numbers start at 1.
	track int
}

// parsePlanAudioRenditions reads the audio renditions a plan publishes, in the
// order the master lists them - which is the order of the source tracks it kept.
func parsePlanAudioRenditions(master string) []planAudioRendition {
	var out []planAudioRendition
	for _, m := range extXMediaAudio.FindAllStringSubmatch(master, -1) {
		out = append(out, planAudioRendition{
			name:  attrOf(m[1], "NAME"),
			lang:  attrOf(m[1], "LANGUAGE"),
			uri:   attrOf(m[1], "URI"),
			track: fileTrackOf(m[1]),
		})
	}
	return out
}

// fileTrackOf reads the packager's X-MKVGO-TRACK, the file's own number for
// the track. 0 when absent or unreadable, which pairs by name as before.
func fileTrackOf(attrs string) int {
	n, err := strconv.Atoi(attrOf(attrs, "X-MKVGO-TRACK"))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// attrOf pulls one quoted attribute out of an EXT-X-MEDIA attribute list.
// Values are quoted-string per RFC 8216 for all three attributes read here.
func attrOf(attrs, key string) string {
	i := strings.Index(attrs, key+`="`)
	if i < 0 {
		return ""
	}
	rest := attrs[i+len(key)+2:]
	before, _, ok := strings.Cut(rest, `"`)
	if !ok {
		return ""
	}
	return before
}

// planRenditionURIFor returns the plan rendition URI carrying the audioTrack-th
// SOURCE audio track, and whether it could be resolved.
//
// Both sequences are in source order, so this walks the source's audio tracks
// and consumes a rendition whenever the two agree on what the track is. A track
// the plan dropped consumes nothing, which is what re-aligns everything after it.
//
// Returns false rather than a guess when the two cannot be aligned: the caller
// then keeps the previous arithmetic, so an unrecognised shape is no worse off
// than before this existed.
func planRenditionURIFor(rends []planAudioRendition, streams []*domainlibrary.MediaStream, audioTrack int) (string, bool) {
	if len(rends) == 0 || audioTrack < 0 {
		return "", false
	}
	next := 0
	idx := -1
	for _, s := range streams {
		if s == nil || s.StreamType != domainlibrary.StreamTypeAudio {
			continue
		}
		idx++
		if next >= len(rends) {
			break
		}
		if !renditionIsTrack(rends[next], s) {
			continue // the plan dropped this source track
		}
		if idx == audioTrack {
			// The published URI carries the plan's OWN query (a cache-busting
			// ?v=<version>); the caller appends the decision query, so hand back
			// the bare resource name.
			name, _, _ := strings.Cut(rends[next].uri, "?")
			if name == "" {
				return "", false
			}
			return name, true
		}
		next++
	}
	return "", false
}

// renditionIsTrack reports whether a published rendition describes this source
// track. The file's own track number, when both the rendition and the stream
// carry one, is the whole answer: names collide and get renumbered by the
// packager, the number does not. Otherwise the plan copies the track's title
// into NAME and its language into LANGUAGE, so those two are the evidence. A
// rendition with neither (an untitled, language-less track) is accepted on
// position alone - refusing it would strand the very files that need this most.
func renditionIsTrack(r planAudioRendition, s *domainlibrary.MediaStream) bool {
	if r.track > 0 && s.SourceTrackID != nil {
		return r.track == *s.SourceTrackID
	}
	if r.name == "" && r.lang == "" {
		return true
	}
	if r.name != "" && s.Title != "" {
		return sameTrackName(normTrackName(r.name), normTrackName(s.Title))
	}
	if r.lang != "" && s.Language != "" {
		return strings.EqualFold(r.lang, s.Language)
	}
	return true
}

// sameTrackName reports whether a published NAME is this title: the title
// itself, or the title numbered by the packager. Two tracks of one group may
// not share a NAME, so the packager keeps the first and calls the next ones
// "<title> 2", "<title> 3"; read as a mismatch, the second track passed for a
// dropped one and every track after it lost its rendition.
func sameTrackName(name, title string) bool {
	if strings.EqualFold(name, title) {
		return true
	}
	if len(name) <= len(title)+1 || !strings.EqualFold(name[:len(title)], title) || name[len(title)] != ' ' {
		return false
	}
	suffix := name[len(title)+1:]
	n, err := strconv.Atoi(suffix)
	return err == nil && n >= 2 && strconv.Itoa(n) == suffix
}

// normTrackName reads a track name the way a viewer does: the packager writes
// a control character of the stored title as its HLS escape ("Português\n"
// against a title ending in a real newline), and runs of whitespace are one
// space. Compared raw, one such title failed to match, and every track after
// it was dropped from the master (Sprite Fright, 2026-10-01).
func normTrackName(s string) string {
	s = strings.NewReplacer(`\n`, " ", `\r`, " ", `\t`, " ", `\"`, `"`).Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// planAudioRenditionsOf reads a plan's master and parses its audio renditions.
// A plan that cannot render its own master yields none, and the caller falls
// back - this is a naming aid, never a gate on serving.
func planAudioRenditionsOf(ctx context.Context, plan apptranscoding.OnDemandPlan) []planAudioRendition {
	if plan == nil {
		return nil
	}
	data, _, err := plan.Resource(ctx, "master.m3u8")
	if err != nil {
		return nil
	}
	return parsePlanAudioRenditions(string(data))
}

// planRenditionOfTrack is the plan's rendition of the track the file numbers
// fileTrackID, by the number the packager publishes on it and nothing else:
// a name or a position is evidence enough to NAME a rendition, not to hand a
// track to another engine.
func planRenditionOfTrack(rends []planAudioRendition, fileTrackID int) (uri string, ok bool) {
	if fileTrackID <= 0 {
		return "", false
	}
	for _, r := range rends {
		if r.track != fileTrackID {
			continue
		}
		name, _, _ := strings.Cut(r.uri, "?")
		return name, name != ""
	}
	return "", false
}

// packagerAudioRenditions moves onto the packager every rendition of a hybrid
// master it can serve verbatim, track by track, in place: the rendition then
// names the plan's own audio playlist, the file's track number and the codec
// string the plan read in the init it serves. A track goes over when the
// decision judged ON THAT TRACK copies it for this client with no filter on
// the samples (PackagerAudioEligible, no resync offset), and the plan
// publishes it under a codec string; every other rendition stays ffmpeg's,
// copied or re-encoded as before. Reports whether the selected track went.
func (h *hlsVODServe) packagerAudioRenditions(r *http.Request, mediaID string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, plan apptranscoding.OnDemandPlan, rends []apptranscoding.AudioRendition, selected int) (selectedOnPackager bool) {
	codecs, ok := plan.(apptranscoding.OnDemandAudioCodecs)
	if !ok || len(rends) == 0 || audioOffsetMsQuery(r) != 0 {
		return false
	}
	published := planAudioRenditionsOf(r.Context(), plan)
	if len(published) == 0 {
		return false
	}
	normalize := h.audioNormalizeGetter != nil && h.audioNormalizeGetter(r.Context())
	client := parseClientCapabilities(r, hdrQuerySupported(r))
	for i := range rends {
		ar := &rends[i]
		src := audioStreamAt(streams, ar.SourceTrackIdx)
		if src == nil || src.SourceTrackID == nil {
			continue
		}
		decision := h.decisionForTrack(r.Context(), item, streams, r, ar.SourceTrackIdx)
		if !apptranscoding.PackagerAudioEligible(decision, normalize, src.Codec, client) {
			continue
		}
		uri, found := planRenditionOfTrack(published, *src.SourceTrackID)
		codec := codecs.AudioCodec(*src.SourceTrackID)
		if !found || codec == "" {
			slog.InfoContext(r.Context(), "hls-vod: the packager's plan does not publish an audio track it could carry, ffmpeg's rendition serves it",
				slog.String("media_id", mediaID), slog.Int("audio_track", ar.SourceTrackIdx),
				slog.String("codec", src.Codec), slog.Bool("published", found))
			continue
		}
		ar.URI, ar.FileTrackID, ar.CodecString = uri, *src.SourceTrackID, codec
		ar.Codec, ar.Profile = strings.ToLower(src.Codec), src.Profile
		ar.SampleRate, ar.Channels, ar.BitrateKbps = renditionShape(src, ar.Codec, 0)
		if ar.SourceTrackIdx == selected {
			selectedOnPackager = true
		}
	}
	return selectedOnPackager
}
