package mkvgo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"regexp"
	"sync"
	"time"

	extmatroska "github.com/gravity-zero/mkvgo/matroska"
	extmkv "github.com/gravity-zero/mkvgo/mkv"
	"github.com/gravity-zero/mkvgo/mkv/reader"
	"github.com/gravity-zero/mkvgo/mp4"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	pkgcache "github.com/eveyproject/evey/internal/pkg/cache"
	"github.com/eveyproject/evey/internal/pkg/metrics"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// ondemand.go - the mkvgo implementation of apptranscoding.OnDemandPackager:
// zero-storage HLS/DASH packaging via mp4.PlanHLS. A plan is a few bounded
// reads (metadata head + Cues for Matroska, the moov for MP4/MOV) and is then
// immutable and concurrency-safe, so we cache one per source and serve every
// segment/playlist/manifest request straight off it - no ffmpeg, no session
// state, no on-disk segments.

const (
	onDemandPlanTTL     = 30 * time.Minute
	onDemandPlanMaxSize = 256
	onDemandCleanup     = 5 * time.Minute
	// onDemandFailureTTL is how long a source that could not be planned is
	// refused without trying again. A failed build is not cheap: a file mkvgo
	// cannot read may still cost a long read before saying so (a mislabelled
	// MPEG-TS read 341 MiB and held up to 512 MiB per attempt, 2026-10-05), and
	// every playlist and segment request of its viewers retried it. The key
	// carries the file's size and mtime, so a repaired file is planned at once.
	onDemandFailureTTL     = 5 * time.Minute
	onDemandFailureMaxSize = 1024
	// onDemandMaxBuilds caps the plans built at once. A build is a bounded read
	// of the head, but a cold disk makes it slow and an audience starting
	// together stacks them up: the cap keeps their memory and their reads from
	// growing with the audience while the ones queued wait their turn. 4 was too
	// few (2026-10-06 run, 91 viewers): three builds stuck 5-7 s behind a busy
	// disk (each a hundred-odd seeks, 0.1-1 s alone) held other titles queued up
	// to 7.8 s, past the 4 s start budget. A build allocates up to ~60 MB in
	// passing, so 16 at once stays under 1 GB.
	onDemandMaxBuilds = 16
	// onDemandSlowBuild is when a build gets named in the log. A plan is a
	// head read of milliseconds; one still running after this is reading far
	// more than a head, and the line naming its file is the only way to know
	// which source a memory peak belongs to (the heap profile names the code,
	// not the file).
	onDemandSlowBuild = 5 * time.Second
)

// OnDemandPackager builds and caches mp4.PlanHLS plans. Safe for concurrent use.
type OnDemandPackager struct {
	plans *pkgcache.TTLCache[apptranscoding.OnDemandPlan]
	// retired holds the window counters of the plans the cache let go.
	retiredMu sync.Mutex
	retired   map[string]int64
	stopper   func()
	// failures remembers, per key, the error of a build that failed, for
	// onDemandFailureTTL.
	failures    *pkgcache.TTLCache[error]
	stopFailure func()
	// builds is the onDemandMaxBuilds semaphore.
	builds chan struct{}
	// subtitleIndex finds the stored subtitle block index of a source, if any
	// (see WithSubtitleIndex).
	subtitleIndex func(path string) (*extmatroska.SubtitleIndex, bool)
	// slowAfter is onDemandSlowBuild, and logger where slow builds are named;
	// fields so a test can shorten the one and read the other.
	slowAfter time.Duration
	logger    *slog.Logger
	// audioDelays measures each Matroska audio track's start delay (native
	// mkvgo, no ffprobe) so Plan can cancel it in presentation without
	// touching the source. Injectable for tests; production passes
	// matroska.AudioStartDelays.
	audioDelays delaysFunc
	// trackList lists a Matroska source's tracks in container order (ID+type),
	// the cheapest possible read (header-only, no Cues/Chapters/Tags), so Plan
	// can resolve KeepAudioTrack's ordinal to a real track ID. Injectable for
	// tests; production passes reader.OpenMeta.
	trackList func(ctx context.Context, path string) ([]extmkv.Track, error)
	// flights collapses concurrent cache misses for the SAME key into one build:
	// plan building can cluster-walk the whole source (SynthesizeIndex), and N
	// players hitting a cold file at stream start would walk it N times in
	// parallel - the weak-NAS I/O-starvation shape of the 2026-07-19 incident.
	// Each flight counts its callers, so one they all left before it got a
	// build slot is dropped instead of built for nobody.
	flightsMu sync.Mutex
	flights   map[string]*planFlight
	// build is the uncached plan construction; a field (like audioDelays /
	// trackList above) so the stampede tests can count builds without a
	// real source.
	build func(ctx context.Context, srcPath string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error)
	// ttl is how long a plan outlives its last use (onDemandPlanTTL; a field
	// so the sliding test need not wait half an hour).
	ttl time.Duration
}

// NewOnDemandPackager returns a packager with an internal plan cache. Call
// Close to stop the cache's background janitor.
func NewOnDemandPackager() *OnDemandPackager {
	c, stop := pkgcache.NewWithMaxSize[apptranscoding.OnDemandPlan](onDemandCleanup, onDemandPlanMaxSize)
	f, stopF := pkgcache.NewWithMaxSize[error](onDemandCleanup, onDemandFailureMaxSize)
	p := &OnDemandPackager{
		plans: c, stopper: stop, ttl: onDemandPlanTTL,
		failures: f, stopFailure: stopF,
		builds:    make(chan struct{}, onDemandMaxBuilds),
		slowAfter: onDemandSlowBuild, logger: slog.Default(),
		audioDelays: func(ctx context.Context, path string) (map[uint64]int64, error) {
			return extmatroska.AudioStartDelays(ctx, path)
		},
		trackList: func(ctx context.Context, path string) ([]extmkv.Track, error) {
			c, err := reader.OpenMeta(ctx, path)
			if err != nil {
				return nil, err
			}
			return c.Tracks, nil
		},
	}
	p.build = p.buildPlan
	c.OnEvict(func(_ string, pl apptranscoding.OnDemandPlan) { p.retire(pl) })
	return p
}

// retire adds a plan leaving the cache to the retired totals, so WindowStats
// keeps counting what it did.
func (p *OnDemandPackager) retire(pl apptranscoding.OnDemandPlan) {
	st, ok := pl.(interface{ Stats() mp4.HLSPlanStats })
	if !ok {
		return
	}
	if op, ok := pl.(*ondemandPlan); ok {
		op.retireReadRatio()
	}
	p.retiredMu.Lock()
	defer p.retiredMu.Unlock()
	if p.retired == nil {
		p.retired = map[string]int64{}
	}
	addWindowStats(p.retired, st.Stats())
	addServedStats(p.retired, pl)
	p.retired["retired_plans"]++
}

// WithSubtitleIndex hands each Matroska plan the subtitle block index already
// stored for its source, so its subtitle segments read those blocks at their
// position instead of walking the video around them. A source without an index
// is planned as before; an index that no longer matches is set aside by mkvgo
// itself and the walk serves. A plan built before its source's index existed
// keeps walking until the plan cache lets it go.
func (p *OnDemandPackager) WithSubtitleIndex(lookup func(path string) (*extmatroska.SubtitleIndex, bool)) *OnDemandPackager {
	p.subtitleIndex = lookup
	return p
}

// WithMaxBuilds replaces the onDemandMaxBuilds cap; n <= 0 keeps it. Call it
// before the packager serves, the semaphore is swapped, not resized.
func (p *OnDemandPackager) WithMaxBuilds(n int) *OnDemandPackager {
	if n > 0 {
		p.builds = make(chan struct{}, n)
	}
	return p
}

// MaxBuilds is the plans that may be built at once.
func (p *OnDemandPackager) MaxBuilds() int { return cap(p.builds) }

// subtitleIndexFor is the stored subtitle index of a Matroska source, or nil
// (no lookup wired, not Matroska, no index stored).
func (p *OnDemandPackager) subtitleIndexFor(srcPath string) mp4.SubtitleBlockIndex {
	if p.subtitleIndex == nil || !IsEBMLContainer(srcPath) {
		return nil
	}
	if ix, ok := p.subtitleIndex(srcPath); ok && ix != nil {
		return ix
	}
	return nil
}

// Close stops the plan cache janitor.
func (p *OnDemandPackager) Close() {
	if p != nil && p.stopper != nil {
		p.stopper()
	}
	if p != nil && p.stopFailure != nil {
		p.stopFailure()
	}
}

// Plan returns a cached-or-freshly-built plan for srcPath. It fails (and the
// caller falls back to ffmpeg) when the source cannot be packaged verbatim -
// an unsupported codec. A Matroska with a missing or misskeyed Cues index is
// now served too (SynthesizeIndex), not refused.
func (p *OnDemandPackager) Plan(ctx context.Context, srcPath string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error) {
	ctx, span := tracing.StartSpan(ctx, "mkvgo.OnDemandPlan")
	defer span.End()

	key := onDemandCacheKey(srcPath, opts)
	if pl, ok := p.plans.Get(key); ok {
		// Sliding: a plan in use stays. mkvgo learns where each track's
		// blocks lie as it serves (a block-ordered source reads ~2x instead of
		// a traversal per window); a fixed expiry dropped that mid-film.
		p.plans.Set(key, pl, p.ttl)
		return pl, nil
	}

	if err, ok := p.failures.Get(key); ok {
		span.RecordError(err)
		return nil, err
	}

	// Concurrent misses for the same key share ONE build (see p.flights). A
	// caller that leaves (seek away, tab close) stops waiting at once. Once the
	// build holds a slot it runs detached to the end and its plan is cached for
	// the next viewer; before that, the last caller leaving drops it from the
	// queue. Errors are shared with the waiters (they all fall back to ffmpeg
	// together) and remembered for onDemandFailureTTL, so the next requests
	// fall back without rebuilding.
	f := p.joinFlight(ctx, key, srcPath, opts)
	select {
	case <-f.done:
	case <-ctx.Done():
		p.leaveFlight(key, f)
		span.RecordError(ctx.Err())
		return nil, ctx.Err()
	}
	if f.err != nil {
		span.RecordError(f.err)
		return nil, f.err
	}
	return f.pl, nil
}

// planFlight is one build shared by every caller missing the same key.
type planFlight struct {
	done chan struct{} // closed once pl or err is set
	pl   apptranscoding.OnDemandPlan
	err  error
	// waiters and started are guarded by flightsMu. left is closed when the
	// last waiter leaves before the build got its slot.
	waiters int
	started bool
	left    chan struct{}
}

// errFlightAbandoned ends a build every caller left while it queued for a
// slot. A cancellation, so it is never remembered as a failure.
var errFlightAbandoned = fmt.Errorf("mkvgo on-demand: every caller left before the plan build got a slot: %w", context.Canceled)

// joinFlight counts the caller in the key's flight, starting it if none runs.
func (p *OnDemandPackager) joinFlight(ctx context.Context, key, srcPath string, opts apptranscoding.OnDemandOptions) *planFlight {
	p.flightsMu.Lock()
	defer p.flightsMu.Unlock()
	if f, ok := p.flights[key]; ok {
		f.waiters++
		return f
	}
	f := &planFlight{done: make(chan struct{}), left: make(chan struct{}), waiters: 1}
	if p.flights == nil {
		p.flights = map[string]*planFlight{}
	}
	p.flights[key] = f
	go p.fly(context.WithoutCancel(ctx), key, f, srcPath, opts)
	return f
}

// leaveFlight counts a caller out; the last one out of a build still queued
// for its slot abandons it, and the next miss starts a new flight.
func (p *OnDemandPackager) leaveFlight(key string, f *planFlight) {
	p.flightsMu.Lock()
	defer p.flightsMu.Unlock()
	f.waiters--
	if f.waiters > 0 || f.started {
		return
	}
	select {
	case <-f.left:
	default:
		close(f.left)
	}
	if p.flights[key] == f {
		delete(p.flights, key)
	}
}

// startFlight claims the build for its slot, unless every caller already left.
func (p *OnDemandPackager) startFlight(f *planFlight) bool {
	p.flightsMu.Lock()
	defer p.flightsMu.Unlock()
	if f.waiters == 0 {
		return false
	}
	f.started = true
	return true
}

// fly runs the flight and hands its result to the callers still waiting.
func (p *OnDemandPackager) fly(ctx context.Context, key string, f *planFlight, srcPath string, opts apptranscoding.OnDemandOptions) {
	pl, err := p.flyOnce(ctx, key, f, srcPath, opts)
	p.flightsMu.Lock()
	if p.flights[key] == f {
		delete(p.flights, key)
	}
	f.pl, f.err = pl, err
	p.flightsMu.Unlock()
	close(f.done)
}

func (p *OnDemandPackager) flyOnce(ctx context.Context, key string, f *planFlight, srcPath string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error) {
	// Re-check under the flight: a prior one may have cached it while this
	// caller missed.
	if pl, ok := p.plans.Get(key); ok {
		return pl, nil
	}
	if err, ok := p.failures.Get(key); ok {
		return nil, err
	}
	pl, err := p.buildNamingTheSlowOnes(ctx, f, srcPath, opts)
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			p.failures.Set(key, err, onDemandFailureTTL)
		}
		return nil, err
	}
	if op, ok := pl.(*ondemandPlan); ok {
		op.pkg, op.key, op.srcPath, op.opts = p, key, srcPath, opts
	}
	p.plans.Set(key, pl, p.ttl)
	return pl, nil
}

// Replan is apptranscoding.OnDemandPackager.Replan. The drop is skipped when
// the cache already holds another plan under that key: a concurrent request
// rebuilt it first.
func (p *OnDemandPackager) Replan(ctx context.Context, stale apptranscoding.OnDemandPlan) (apptranscoding.OnDemandPlan, error) {
	sp, ok := stale.(*ondemandPlan)
	if !ok || sp.pkg != p {
		return nil, fmt.Errorf("mkvgo on-demand: replan of a plan this packager did not build (%T)", stale)
	}
	if cur, ok := p.plans.Get(sp.key); ok && cur == stale {
		p.plans.Delete(sp.key)
	}
	p.logger.InfoContext(ctx, "mkvgo on-demand: source changed under its plan, rebuilding",
		slog.String("path", sp.srcPath))
	return p.Plan(ctx, sp.srcPath, sp.opts)
}

// WindowStats sums the window counters of every plan the cache holds
// (mkvgo HLSPlan.Stats: each window build is a read of the source, a rebuild
// one that read the same window again), plus "plans", how many were summed,
// and the counters of every plan the cache has let go since the process
// started ("retired_plans" of them): each counter only grows, so a caller
// wanting a run's share diffs two snapshots and never reads a negative.
func (p *OnDemandPackager) WindowStats() map[string]int64 {
	out := map[string]int64{}
	p.retiredMu.Lock()
	maps.Copy(out, p.retired)
	p.retiredMu.Unlock()
	for _, v := range p.plans.Held() {
		pl, ok := v.(interface{ Stats() mp4.HLSPlanStats })
		if !ok {
			continue
		}
		out["plans"]++
		addWindowStats(out, pl.Stats())
		addServedStats(out, v)
	}
	return out
}

// addServedStats adds what Evey handed out from pl and whether pl read over
// the ratio bar: "served_to_clients_bytes" beside "source_read_bytes" is the
// read ratio of the plans summed, "plans_read_over_ratio" how many of them
// read more than readRatioFlag times what they served.
func addServedStats(out map[string]int64, pl apptranscoding.OnDemandPlan) {
	op, ok := pl.(*ondemandPlan)
	if !ok {
		return
	}
	served, over := op.servedStats()
	out["served_to_clients_bytes"] += served
	if over {
		out["plans_read_over_ratio"]++
	}
}

func addWindowStats(out map[string]int64, st mp4.HLSPlanStats) {
	out["window_builds"] += st.WindowBuilds
	out["window_rebuilds"] += st.WindowRebuilds
	out["shared_renditions"] += st.SharedRenditions
	out["waited_builds"] += st.WaitedBuilds
	out["evictions"] += st.Evictions
	out["built_bytes"] += st.BuiltBytes
	out["served_bytes"] += st.ServedBytes
	out["dropped_bytes"] += st.DroppedBytes
	out["subtitle_walks"] += st.SubtitleWalks
	out["subtitle_indexed_blocks"] += st.SubtitleIndexedBlocks
	// mkvgo 0.42: the walk cap, the streaming path and the Cues-derived
	// subtitle index each say how often they engaged.
	out["slot_waits"] += st.SlotWaits
	out["streamed_segments"] += st.StreamedSegments
	out["stream_fallbacks"] += st.StreamFallbacks
	out["table_builds"] += st.TableBuilds
	out["table_evictions"] += st.TableEvictions
	out["undeclared_zlib_blocks"] += st.UndeclaredZlibBlocks
	out["subtitle_cue_indexed"] += st.SubtitleCueIndexed
	out["subtitle_cue_unverified"] += st.SubtitleCueUnverified
	out["spread_laced_tracks"] += st.SpreadLacedTracks
	// mkvgo 0.53: the bytes the plan read from its source since it was built
	// (the build itself not counted) - the in-process "app read" of the load test.
	out["source_read_bytes"] += st.SourceReadBytes
	// mkvgo 0.58: that total split between the window walks and the segment
	// copies (a local file's segments are copied from the page cache the walk
	// just filled); walk + copy = source.
	out["walk_read_bytes"] += st.WalkReadBytes
	out["copy_read_bytes"] += st.CopyReadBytes
	// mkvgo 0.54: the segments served from the bytes their window's walk had
	// already read, the tables that fell back to copying from the source, and
	// the walks that looked for a track stored apart from the video in the
	// source's uncued regions (and found it) - a run says whether each engaged.
	out["kept_segments"] += st.KeptSegments
	out["kept_fallbacks"] += st.KeptFallbacks
	out["far_lookups"] += st.FarLookups
	out["far_hits"] += st.FarHits
	// mkvgo 0.55: what Open handed out beside Resource (served_bytes + this is
	// what the plans served), the media segments served either way, and the
	// damaged regions the windows passed over or were refused on.
	out["streamed_bytes"] += st.StreamedBytes
	out["served_segments"] += st.ServedSegments
	out["damage_skips"] += st.DamageSkips
	out["damage_refusals"] += st.DamageRefusals
}

// WalksInFlight is how many source windows the process is reading right now,
// across every plan (mp4.WalksInFlight). The gauge behind the walk cap.
func WalksInFlight() int64 { return mp4.WalksInFlight() }

// buildNamingTheSlowOnes runs one build under the onDemandMaxBuilds cap and
// names any that outlasts slowAfter: once while it is still running, because a
// build stuck behind a saturated disk only ends after the peak it caused, and
// once at the end with what it cost. A flight every caller left while it
// queued gives up its turn without building.
func (p *OnDemandPackager) buildNamingTheSlowOnes(ctx context.Context, f *planFlight, srcPath string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error) {
	queued := time.Now()
	select {
	case p.builds <- struct{}{}:
	case <-f.left:
		return nil, errFlightAbandoned
	}
	defer func() { <-p.builds }()
	if !p.startFlight(f) {
		return nil, errFlightAbandoned
	}
	started := time.Now()
	stillRunning := time.AfterFunc(p.slowAfter, func() {
		p.logger.WarnContext(ctx, "mkvgo on-demand: plan build still running",
			slog.String("path", srcPath),
			slog.Int64("running_ms", time.Since(started).Milliseconds()),
			slog.Int("builds_running", len(p.builds)))
	})
	pl, err := p.build(ctx, srcPath, opts)
	metrics.MkvgoPlanBuildSeconds.WithLabelValues(buildResult(err)).Observe(time.Since(started).Seconds())
	if !stillRunning.Stop() {
		args := []any{
			slog.String("path", srcPath),
			slog.Int64("build_ms", time.Since(started).Milliseconds()),
			slog.Int64("queued_ms", started.Sub(queued).Milliseconds()),
		}
		if err != nil {
			args = append(args, slog.Any("err", err))
		}
		p.logger.WarnContext(ctx, "mkvgo on-demand: slow plan build", args...)
	}
	return pl, err
}

// buildResult labels a build for the histogram: ok, cancelled or failed.
func buildResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "cancelled"
	default:
		return "failed"
	}
}

// buildPlan is the uncached construction Plan's flight runs: options
// assembly, best-effort Matroska probes, then mp4.PlanHLS.
func (p *OnDemandPackager) buildPlan(ctx context.Context, srcPath string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error) {
	// ChapterMarkers is hardcoded on: per mp4.Options docs, it is additive and
	// byte-identical for a chapterless source (no re-cut, no decode either way),
	// so there is no reason to gate it behind an option.
	//
	// SynthesizeIndex serves a source whose Cues are missing or key the wrong
	// tracks (the Highwaymen/Eli defect) by walking its clusters ONCE
	// (structure-only) to build the video index in memory - instead of
	// refusing the plan and falling back to a full ffmpeg transcode. It costs
	// nothing on a healthy file (the walk only fires when no usable video cue
	// exists) and the resulting plan is cached, so the walk is paid once. This
	// is the fast-seek path for un-indexed files AND for read-only media where
	// the on-disk reindex cannot write.
	// SkipUnsupported: a codec MP4 cannot carry (TrueHD, LPCM, Vorbis - routine in
	// a Blu-ray remux) makes PlanHLS fail HARD, which took the whole plan down and
	// sent a perfectly copy-eligible VIDEO to a full ffmpeg re-encode. Dropping the
	// track is exactly right here: Evey re-encodes any audio it can't carry anyway
	// (the hybrid rung), so the packager never needed to carry it. The admin remux
	// path has always passed this (adapter.go); the serving path had not.
	// NoIFrames: no client uses the I-frame stream (scrubbing uses trickplay),
	// and a stray AVPlayer request for it cost a keyframe walk on the NAS.
	o := planOptions(opts.SegmentMs)
	// Audio start-delay resync, in presentation only, nothing written: the
	// same per-track defect the admin retimer repairs on disk (audio_retime.go)
	// is cancelled here at packaging time for a source the operator hasn't
	// repaired yet (or can't - a read-only mount). AudioStartDelays is
	// Matroska-only; best-effort like SynthesizeIndex above - a probe failure
	// must not refuse the plan, it just serves without the resync.
	if IsEBMLContainer(srcPath) && p.audioDelays != nil {
		if delays, derr := p.audioDelays(ctx, srcPath); derr == nil {
			o.AudioPresentationShift = audioPresentationShift(delays)
		} else {
			slog.WarnContext(ctx, "mkvgo on-demand: audio-delay probe failed, serving without resync",
				slog.String("path", srcPath), slog.Any("err", derr))
		}
	}
	// KeepAudioTrack: a Virtual Edit Layer trim (mp4.Options.KeepTracks) to a
	// single audio track - video and every subtitle stay. Off by default (nil,
	// the operator flag gates it), and best-effort like the resync above: a
	// track-listing failure serves the untrimmed presentation rather than
	// refusing the plan.
	if opts.KeepAudioTrack != nil && IsEBMLContainer(srcPath) && p.trackList != nil {
		if tracks, terr := p.trackList(ctx, srcPath); terr == nil {
			o.KeepTracks = keepTracksFor(tracks, *opts.KeepAudioTrack)
		} else {
			slog.WarnContext(ctx, "mkvgo on-demand: track list failed, serving every track",
				slog.String("path", srcPath), slog.Any("err", terr))
		}
	}
	// A Dolby Vision track converted on the caller's word (it knows the
	// source's streams and the client): nothing is read here to decide it.
	// Matroska only - mkvgo refuses the conversion on an MP4 source's plan,
	// which is then packaged as stored and never routed here for its video.
	if IsEBMLContainer(srcPath) {
		switch opts.DolbyVision {
		case apptranscoding.OnDemandDolbyVisionBaseLayer:
			o.DolbyVision = extmkv.DolbyVisionToBaseLayer
		case apptranscoding.OnDemandDolbyVisionProfile81:
			o.DolbyVision = extmkv.DolbyVisionToProfile81
		}
	}
	if ix := p.subtitleIndexFor(srcPath); ix != nil {
		o.SubtitleIndex = ix
	}
	if opts.URLPrefix != "" {
		prefix := opts.URLPrefix
		o.RewriteURL = func(name string) string { return prefix + name }
	}
	if opts.AESRotateSegments > 0 && len(opts.AESKeys) >= 2 {
		keys := make([]mp4.HLSKey, len(opts.AESKeys))
		for i, k := range opts.AESKeys {
			keys[i] = mp4.HLSKey{Key: k.Key, KeyURI: k.URI}
		}
		o.Encrypt = &mp4.HLSEncryption{RotateEverySegments: opts.AESRotateSegments, Keys: keys}
	} else if len(opts.AESKey) > 0 {
		o.Encrypt = &mp4.HLSEncryption{Key: opts.AESKey, KeyURI: opts.AESKeyURI}
	}

	hp, err := mp4.PlanHLS(ctx, srcPath, o)
	if err != nil {
		return nil, fmt.Errorf("mkvgo PlanHLS %q: %w", srcPath, err)
	}

	pl := &ondemandPlan{plan: hp}
	// The DASH manifest is pre-built at plan time; probe it once (a field read,
	// not a segment build) so HasDASH is O(1) on the hot path.
	if _, _, derr := hp.Resource(ctx, "manifest.mpd"); derr == nil {
		pl.hasDASH = true
	}
	return pl, nil
}

// planOptions is the option set every on-demand plan starts from, single
// source and chain alike.
//
// SignedCompositionOffsets: a B-frame video keeps its composition offsets
// signed around a first frame that presents when it decodes, with no shift
// and no edit list to take one back. Chrome's MSE and Media3's DASH ignore an
// edit list that opens with an empty edit, and showed the picture late by the
// reordering depth (84 ms on an x264 B-pyramid). Init and segments both
// change with it, so it is one setting for every plan.
func planOptions(segmentMs int64) mp4.Options {
	return mp4.Options{
		SegmentMs:                segmentMs,
		ChapterMarkers:           true,
		SynthesizeIndex:          true,
		SkipUnsupported:          true,
		NoIFrames:                true,
		SignedCompositionOffsets: true,
	}
}

// onDemandCacheKey keys a plan by the source identity (path + size + mtime, the
// scanner's own change-detection fingerprint) and the packaging options that
// change the bytes. A replaced/re-scanned source yields a new key, so a stale
// plan is never served. The URLPrefix is constant in practice, but keying on it
// keeps prefixed and unprefixed plans distinct if that ever changes.
//
// The AES key is hashed into the key (not just its length): the encrypted
// segment bytes depend on the exact key, so a rotated secret - same file, new
// derived key - must not alias onto a plan encrypted with the old key. The
// KeyURI rides along since it changes the playlists' EXT-X-KEY line.
func onDemandCacheKey(srcPath string, opts apptranscoding.OnDemandOptions) string {
	var mtime, size int64
	if fi, err := os.Stat(srcPath); err == nil {
		mtime = fi.ModTime().UnixNano()
		size = fi.Size()
	}
	keyTag := ""
	if opts.AESRotateSegments > 0 && len(opts.AESKeys) >= 2 {
		// Rotation: hash every key + URI and the period so a rotated presentation
		// never aliases onto the single-key plan (or a different rotation).
		h := sha256.New()
		fmt.Fprintf(h, "rot:%d:", opts.AESRotateSegments)
		for _, k := range opts.AESKeys {
			h.Write(k.Key)
			h.Write([]byte{0})
			h.Write([]byte(k.URI))
			h.Write([]byte{0})
		}
		keyTag = "rot" + hex.EncodeToString(h.Sum(nil)[:8])
	} else if len(opts.AESKey) > 0 {
		sum := sha256.Sum256(opts.AESKey)
		keyTag = hex.EncodeToString(sum[:8]) + ":" + opts.AESKeyURI
	}
	audioTrackTag := "-"
	if opts.KeepAudioTrack != nil {
		audioTrackTag = fmt.Sprintf("a%d", *opts.KeepAudioTrack)
	}
	switch opts.DolbyVision {
	case apptranscoding.OnDemandDolbyVisionBaseLayer:
		audioTrackTag += "|bl"
	case apptranscoding.OnDemandDolbyVisionProfile81:
		audioTrackTag += "|p8"
	}
	return fmt.Sprintf("%s|%d|%d|%d|%s|%s|%s", srcPath, size, mtime, opts.SegmentMs, opts.URLPrefix, keyTag, audioTrackTag)
}

// keepTracksFor resolves mp4.Options.KeepTracks for a trimmed plan: the
// (first) video track and every subtitle track are always kept; the audio
// set narrows to the ordinal-th audio track in container order (0-based,
// matching resolveAudioTrack's numbering). An out-of-range ordinal keeps no
// audio track rather than falling back to "every audio track" - a stale
// request must not silently defeat the trim.
func keepTracksFor(tracks []extmkv.Track, audioOrdinal int) []uint64 {
	var kept []uint64
	videoKept := false
	audioIdx := 0
	for _, t := range tracks {
		switch t.Type {
		case extmkv.VideoTrack:
			if !videoKept {
				kept = append(kept, t.ID)
				videoKept = true
			}
		case extmkv.AudioTrack:
			if audioIdx == audioOrdinal {
				kept = append(kept, t.ID)
			}
			audioIdx++
		case extmkv.SubtitleTrack:
			kept = append(kept, t.ID)
		}
	}
	return kept
}

// delaysFunc measures each audio track's start delay (Matroska track number ->
// nanoseconds, positive = late). Injectable for tests; production passes
// matroska.AudioStartDelays. It lived beside the persistent retime adapter
// until that was removed - the retime that rewrote 98 files on 2026-07-13 -
// and stayed here because CANCELLING a delay in presentation touches nothing
// on disk and is a different thing entirely.
type delaysFunc func(ctx context.Context, path string) (map[uint64]int64, error)

// audioDelayFloorNs is the delay below which a track is considered aligned:
// codec priming territory (tens of ms), never a defect. Mirrors
// maintenance.AudioDelayFlagSec.
const audioDelayFloorNs = 100_000_000

// audioPresentationShift floors AudioStartDelays' raw map to mp4.Options.
// AudioPresentationShift: only tracks past audioDelayFloorNs are shifted, so
// codec priming (tens of ms) never moves a healthy file's presentation. The
// value is passed
// through UNNEGATED - unlike RetimeTracks' persistent shift, which takes the
// negated delay, AudioPresentationShift takes AudioStartDelays' sign
// directly (positive = presented earlier).
func audioPresentationShift(delays map[uint64]int64) map[uint64]int64 {
	var shift map[uint64]int64
	for track, ns := range delays {
		if ns > audioDelayFloorNs {
			if shift == nil {
				shift = make(map[uint64]int64, len(delays))
			}
			shift[track] = ns
		}
	}
	return shift
}

// ondemandPlan wraps *mp4.HLSPlan to satisfy apptranscoding.OnDemandPlan.
// pkg, key, srcPath and opts are set by the packager that cached it, for
// Replan.
type ondemandPlan struct {
	plan    *mp4.HLSPlan
	hasDASH bool

	pkg     *OnDemandPackager
	key     string
	srcPath string
	opts    apptranscoding.OnDemandOptions

	// watch counts what the plan served, for its read ratio
	// (ondemand_readratio.go).
	watch servedWatch
}

func (p *ondemandPlan) Resource(ctx context.Context, name string) ([]byte, string, error) {
	data, ct, err := p.plan.Resource(ctx, name)
	return data, ct, sourceChangedErr(err)
}

// Open is apptranscoding.OnDemandOpener: a media segment streams from the file
// as it is written, AES-128 encrypted ones included (mkvgo 0.52); everything
// else - playlists, inits, subtitles, a converted segment - comes back whole,
// as Resource would return it (Stats().StreamFallbacks counts those). Either
// way the plan counts what goes out, not what was opened: a HEAD answered off
// a whole handle serves nothing.
func (p *ondemandPlan) Open(ctx context.Context, name string) (apptranscoding.OnDemandResource, error) {
	h, err := p.plan.Open(ctx, name)
	if err != nil {
		return nil, sourceChangedErr(err)
	}
	return &countedResource{OnDemandResource: h, plan: p}, nil
}

// Stat is apptranscoding.OnDemandStater (mkvgo 0.56).
func (p *ondemandPlan) Stat(ctx context.Context, name string) (size int64, etag, contentType string, ok bool, err error) {
	p.watch.statCalls.Add(1)
	size, etag, contentType, ok, err = p.plan.Stat(ctx, name)
	return size, etag, contentType, ok, sourceChangedErr(err)
}

func (p *ondemandPlan) SourceID() string { return p.plan.SourceID() }

// sourceChangedErr makes mkvgo's refusal of a replaced source the port's
// apptranscoding.ErrSourceChanged, its refusal of a window inside a long
// damaged region apptranscoding.ErrSourceDamaged, and a name the plan does not
// serve apptranscoding.ErrNoResource, keeping mkvgo's error (the offset, the
// repair) in the chain.
func sourceChangedErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mp4.ErrSourceChanged):
		return fmt.Errorf("%w: %w", apptranscoding.ErrSourceChanged, err)
	case errors.Is(err, reader.ErrDamagedRegion):
		return fmt.Errorf("%w: %w", apptranscoding.ErrSourceDamaged, err)
	case errors.Is(err, mp4.ErrNoResource):
		return fmt.Errorf("%w: %w", apptranscoding.ErrNoResource, err)
	}
	return err
}

// supplementalCodecsRe reads the SUPPLEMENTAL-CODECS attribute of a master.
var supplementalCodecsRe = regexp.MustCompile(`SUPPLEMENTAL-CODECS="([^"]+)"`)

// VideoSupplementalCodecs is the SUPPLEMENTAL-CODECS value of the plan's own
// master (apptranscoding.OnDemandSupplementalCodecs): mkvgo writes it for a
// track it serves as Dolby Vision profile 8.1, stored so or converted.
func (p *ondemandPlan) VideoSupplementalCodecs() string {
	if m := supplementalCodecsRe.FindSubmatch(p.plan.MasterPlaylist()); m != nil {
		return string(m[1])
	}
	return ""
}

// DolbyVisionProfile81 reports a plan built with the profile 8.1 conversion
// whose master names the result (apptranscoding.OnDemandDolbyVisionPlan).
func (p *ondemandPlan) DolbyVisionProfile81() bool {
	return p.opts.DolbyVision == apptranscoding.OnDemandDolbyVisionProfile81 && p.VideoSupplementalCodecs() != ""
}

// VideoCodec is the video track's RFC 6381 string as the plan's master writes
// it (apptranscoding.OnDemandCodecs).
func (p *ondemandPlan) VideoCodec() string {
	for _, c := range p.plan.Codecs() {
		if c.Type == extmkv.VideoTrack {
			return c.RFC6381
		}
	}
	return ""
}

// AudioCodec is the RFC 6381 string of the audio track the file numbers
// fileTrackID, as the plan's master writes it
// (apptranscoding.OnDemandAudioCodecs).
func (p *ondemandPlan) AudioCodec(fileTrackID int) string {
	if fileTrackID <= 0 {
		return ""
	}
	for _, c := range p.plan.Codecs() {
		if c.Type == extmkv.AudioTrack && c.TrackID == uint64(fileTrackID) {
			return c.RFC6381
		}
	}
	return ""
}

func (p *ondemandPlan) Resources() []string { return p.plan.Resources() }

func (p *ondemandPlan) NumSegments() int { return p.plan.NumSegments() }

func (p *ondemandPlan) HasDASH() bool { return p.hasDASH }

// Stats is the plan's window counters (see OnDemandPackager.WindowStats).
func (p *ondemandPlan) Stats() mp4.HLSPlanStats {
	if p.plan == nil {
		return mp4.HLSPlanStats{}
	}
	return p.plan.Stats()
}
