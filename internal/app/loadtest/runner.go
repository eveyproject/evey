package loadtest

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eveyproject/evey/internal/pkg/sysinfo"
)

// maxRequestTimeout is the ceiling applied to the http.Client passed to New:
// a load test must never let a single stuck request hang the whole run past
// what a real player would tolerate.
const maxRequestTimeout = 30 * time.Second

// eventKind classifies a message a viewer goroutine sends back to the run
// loop, the single owner of all cross-viewer state.
type eventKind int

const (
	evTargetDuration eventKind = iota
	evTTFF
	evSegment
	evAdmissionFull
	evTokenExpired
	evViewerError
	// evCandidateSkipped: an mkvgo-typed viewer's candidate media wasn't
	// actually served by mkvgo. It never becomes a counted viewer; the run
	// loop retries the same ramp slot against the next distinct candidate.
	evCandidateSkipped
)

type viewerEvent struct {
	kind eventKind
	vt   viewerType
	ms   int
	// segMs is the duration of the segment an evSegment fetched (its EXTINF),
	// 0 when the playlist did not say.
	segMs int
	// slot is the 1-based ramp slot the sending viewer was assigned at
	// spawn time. Only ModeFlash's verdict needs it (to bucket TTFF/shed
	// outcomes per viewer, since flash has no meaningful "tier" ordering);
	// every other mode ignores it.
	slot int
	// servedBy is the X-Evey-Served-By of an evTTFF's first segment: the path
	// the server actually chose for this viewer (mkvgo, ffmpeg-copy, transcode).
	servedBy string
	// mediaID identifies the candidate an evCandidateSkipped event is about,
	// so the pool can retire the title instead of re-offering it forever.
	mediaID string
	detail  string
}

// Runner drives one load test at a time against the server's own HTTP stack.
type Runner struct {
	httpClient    *http.Client
	media         MediaLister
	activeStreams func() int
	logger        *slog.Logger

	// reapSessions, when wired, asks the server to kill the run's OWN leftover
	// streaming sessions (by media ID). See WithSessionReaper.
	reapSessions func(mediaIDs []string)
	// holdPlayback raises the server's "someone is watching" signal for the
	// whole run and returns its release (see WithPlaybackSignal).
	holdPlayback func() (release func())
	// windowStats reads the packager's cumulative window counters (see
	// WithWindowStats).
	windowStats func() map[string]int64
	// clientHistory counts the recent playbacks by recorded device type (see
	// WithClientHistory).
	clientHistory func(ctx context.Context) (map[PlaybackDevice]int, error)
	// dialRedirect points the run's connections to the public address at the
	// proxy's local address (see WithDialRedirect). nil: the public path.
	dialRedirect *DialRedirect
	// uplinkURL is where the line's upload is measured (see WithUplinkProbe).
	// Empty: not measured.
	uplinkURL string

	// servedBytes is the running total of bytes every viewer has pulled this
	// run - which is exactly what the server had to push. It is the honest
	// measure of served throughput: the simulated viewers reach the server
	// over loopback, so no NIC counter would see this traffic. Reset at the
	// start of each run (only one runs at a time).
	servedBytes atomic.Int64

	// counters is where the resource sampler reads CPU/memory/disk from. nil
	// means the server's own cgroup; tests inject a modelled machine.
	counters counterSource
	// appReadBytes counts, in-process, the bytes the packager has read from its
	// sources so far (see WithAppReadCounter). nil: not measured.
	appReadBytes func() int64
	// appServedBytes counts what the packager served so far, the denominator
	// of its read amplification (see WithAppServedCounter). nil: not measured.
	appServedBytes func() int64
	// appCopyBytes counts what the packager read again to copy segments out
	// (see WithAppCopyCounter). nil: not measured.
	appCopyBytes func() int64
	// forgetPlayback clears the "someone is watching" signal for these media
	// (see WithPlaybackForget). nil: not wired.
	forgetPlayback func(mediaIDs []string)

	// evictFile drops one file from the OS page cache (cold-cache mode). The
	// real one is posix_fadvise; tests record the calls instead.
	evictFile func(path string) error
	// mountFSType names the filesystem behind a library path (see libraryStorage);
	// swapped in tests, sysinfo.MountFSType in production.
	mountFSType func(path string) string

	// fetchElapsed is how long a fetch that got an answer took, from its start
	// and the answer's headers: the wall clock in production, a latency the
	// fake server declares in tests, so a verdict there never rides on how
	// fast the machine running them happens to be.
	fetchElapsed func(start time.Time, header http.Header) time.Duration

	// liveViewers is the audience size RIGHT NOW, updated as each viewer is
	// spawned or shed rather than once per tier. Status() reads it, so a caller
	// polling mid-resize sees the audience actually in flight instead of the
	// count from before the batch joined.
	liveViewers atomic.Int64

	// audienceEpoch bumps whenever viewers are shed. Their sessions on the
	// server are over, which anything modelling per-session capacity needs to
	// know.
	audienceEpoch atomic.Int64

	// liveTranscodeViewers is how many of the live audience are on the transcode
	// path - the ones that actually cost an encoder. Kept alongside the headcount
	// because the scarce resource on a real box is the encoder, not the number of
	// people watching: direct play is nearly free.
	liveTranscodeViewers atomic.Int64

	mu              sync.Mutex
	running         bool
	cancelFn        context.CancelFunc
	cancelRequested bool
	runStartedAt    time.Time
	status          Status
}

// New builds a Runner. httpClient is the caller's own client (its per-request
// timeout is clamped to 30s if unset or larger); media supplies the pool of
// streamable candidates; activeStreams reports how many real viewers are
// currently streaming, so Start can refuse to load test on top of them.
func New(httpClient *http.Client, media MediaLister, activeStreams func() int, logger *slog.Logger) *Runner {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	if httpClient.Timeout <= 0 || httpClient.Timeout > maxRequestTimeout {
		httpClient.Timeout = maxRequestTimeout
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		httpClient:    httpClient,
		media:         media,
		activeStreams: activeStreams,
		logger:        logger,
		fetchElapsed:  func(start time.Time, _ http.Header) time.Duration { return time.Since(start) },
		evictFile:     evictFromCache,
		mountFSType:   sysinfo.MountFSType,
		status:        Status{Phase: "idle"},
	}
}

// WithSessionReaper wires the hook the runner uses to kill ITS OWN leftover
// streaming sessions server-side, by media ID. An admitted encoder session
// outlives the simulated viewer that started it - the server only reclaims it
// on an inactivity timeout minutes long - so between tiers those leftovers
// still hold their admission slots and get the NEXT tier refused for load it
// does not produce (measured live 2026-08-30: a box calibrated for 25 streams
// reported "holds 1"). Reaping aggressively is safe: a run never starts over
// real viewers (see Start), so every live session is the run's own.
// Chainable; nil (the default) disables reaping.
func (r *Runner) WithSessionReaper(reap func(mediaIDs []string)) *Runner {
	r.reapSessions = reap
	return r
}

// WithPlaybackSignal makes a run count as playback from the moment it starts,
// exactly as a first real viewer does: background workers (analysis, trickplay,
// backfills) yield for the whole run. The simulated viewers raise that signal
// themselves, but only once they exist - the storage probe and the cache
// eviction that precede them ran with every background job still competing for
// the disk being measured.
func (r *Runner) WithPlaybackSignal(hold func() (release func())) *Runner {
	r.holdPlayback = hold
	return r
}

// WithWindowStats lets a run report what its viewers cost the on-demand
// packager: how many times a window of a source was read, how many of those
// read a window again, how many bytes were built and thrown away. The disks
// read 2.4x to 6.4x what the server served in the 2026-10-05 runs while the
// packager alone reads 1.1x: these counters say whether the difference is the
// packager reading the same window twice.
func (r *Runner) WithWindowStats(read func() map[string]int64) *Runner {
	r.windowStats = read
	return r
}

// WithAppReadCounter wires the in-process count of the bytes the packager
// read from its sources: what the CODE asked for, as opposed to what the disks
// delivered. /proc/self/io would say the same and cannot be read - the server
// is non-dumpable - so the packager's own reader counts instead. Unwired, the
// report says the figure was not measured rather than printing a zero.
func (r *Runner) WithAppReadCounter(read func() int64) *Runner {
	r.appReadBytes = read
	return r
}

// WithAppServedCounter wires the in-process count of the bytes the packager
// served, so its read amplification is its reads over its own output rather
// than over every viewer's, ffmpeg ones included.
func (r *Runner) WithAppServedCounter(served func() int64) *Runner {
	r.appServedBytes = served
	return r
}

// WithAppCopyCounter wires the in-process count of the bytes the packager read
// again to copy its segments out, apart from its window walks (the read
// counter): a local file's copies come from the page cache, so the report
// shows them beside the reads instead of inside them.
func (r *Runner) WithAppCopyCounter(copied func() int64) *Runner {
	r.appCopyBytes = copied
	return r
}

// WithPlaybackForget lets the run clear, at its end, the playback activity its
// simulated viewers raised. The server keeps a title "being watched" for a
// minute after its last request; without the purge the next run (or a
// background job waiting for the server to go quiet) saw the run's own ghosts
// for that minute and refused to start.
func (r *Runner) WithPlaybackForget(forget func(mediaIDs []string)) *Runner {
	r.forgetPlayback = forget
	return r
}

// WithClientHistory lets a "clients:history" run read the server's own
// playbacks of the last days, counted by recorded device. Without it such
// a run falls back to DefaultClientMix.
func (r *Runner) WithClientHistory(read func(ctx context.Context) (map[PlaybackDevice]int, error)) *Runner {
	r.clientHistory = read
	return r
}

// WithDialRedirect hands the run the redirect its HTTP client's dialer goes
// through, so a run can reach a proxy on the local network at its local
// address instead of the router's public one (see skipRouterLoop). The client
// must dial through d.Wrap.
func (r *Runner) WithDialRedirect(d *DialRedirect) *Runner {
	r.dialRedirect = d
	return r
}

// WithUplinkProbe makes every run measure the upload of the line in front of
// the server against probeURL before its viewers start (see measureUplink),
// and report how many viewers outside it carries.
func (r *Runner) WithUplinkProbe(probeURL string) *Runner {
	r.uplinkURL = probeURL
	return r
}

// resolveClientMix turns "clients:history" into the stated mix it stands for,
// so the run and its report name the proportions that were actually played,
// and rejects a stated mix naming an unknown profile before anything starts.
func (r *Runner) resolveClientMix(ctx context.Context, cfg Config) (Config, error) {
	spec, ok := strings.CutPrefix(cfg.Scenario, ScenarioClients+":")
	if !ok {
		return cfg, nil
	}
	if spec == ClientMixHistory {
		spec = DefaultClientMix
		var counts map[PlaybackDevice]int
		var err error
		if r.clientHistory != nil {
			counts, err = r.clientHistory(ctx)
		}
		if mix, enough := clientMixFromHistory(counts); err == nil && enough {
			spec = mix
		} else {
			r.logger.Info("loadtest: too few recent playbacks to read the audience's clients, using the default mix",
				"mix", spec, "err", err)
		}
		cfg.Scenario = ScenarioClients + ":" + spec
	}
	if _, err := parseClientMix(spec); err != nil {
		return cfg, fmt.Errorf("%w: %w", ErrUnknownScenario, err)
	}
	return cfg, nil
}

// logWindowStats logs what the run added to the packager's counters. The
// packager keeps the counts of the plans its cache let go, so the difference
// is the run's own; "plans" says how many plans the cache held at the end.
func (r *Runner) logWindowStats(before, after map[string]int64) {
	keys := make([]string, 0, len(after))
	for k := range after {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	args := make([]any, 0, 2*len(keys)+2)
	for _, k := range keys {
		v := after[k]
		if k != "plans" {
			v -= before[k]
		}
		args = append(args, k, v)
	}
	if b := after["window_builds"] - before["window_builds"]; b > 0 {
		args = append(args, "rebuild_pct", (after["window_rebuilds"]-before["window_rebuilds"])*100/b)
	}
	r.logger.Info("loadtest: packager windows", args...)
}

// Start kicks off a run asynchronously. It refuses to start when a run is
// already in progress (ErrAlreadyRunning) or when real viewers are currently
// streaming (ErrStreamsActive): a load test must never compete with real
// traffic for capacity, and never skew its own measurement by doing so.
func (r *Runner) Start(ctx context.Context, cfg Config) error {
	if r.activeStreams != nil && r.activeStreams() > 0 {
		return ErrStreamsActive
	}
	cfg, err := cfg.withDefaults()
	if err != nil {
		return err
	}
	if cfg, err = r.resolveClientMix(ctx, cfg); err != nil {
		return err
	}

	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return ErrAlreadyRunning
	}
	runCtx, cancel := context.WithTimeout(ctx, cfg.MaxDuration)
	r.running = true
	r.cancelFn = cancel
	r.cancelRequested = false
	r.runStartedAt = time.Now()
	r.status = Status{Running: true, Phase: "starting", Viewers: 0}
	r.mu.Unlock()

	go r.run(runCtx, cfg)
	return nil
}

// Cancel stops the current run, if any, and lets it report StopCancelled
// with whatever it had measured so far. It is a no-op when no run is active.
func (r *Runner) Cancel() {
	r.mu.Lock()
	r.cancelRequested = true
	cancel := r.cancelFn
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Status returns a live snapshot of the current (or most recently finished)
// run.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.status
	if r.running {
		st.Elapsed = time.Since(r.runStartedAt)
		// The audience as it stands this instant, not as of the last tier
		// boundary: a batch of ten joining takes a moment, and a caller polling
		// through it must see the truth.
		st.Viewers = int(r.liveViewers.Load())
	}
	return st
}

func (r *Runner) setStatus(phase string, viewers int) {
	r.mu.Lock()
	r.status.Phase = phase
	r.status.Viewers = viewers
	r.mu.Unlock()
}

func (r *Runner) wasCancelRequested() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cancelRequested
}

// heapSitesLogged is how many allocation sites the final heap profile logs;
// heapPeakSitesLogged how many each peak profile does; mediaWaitSitesLogged how
// many places the leftover media requests are parked at.
const (
	heapSitesLogged      = 12
	heapPeakSitesLogged  = 6
	mediaWaitSitesLogged = 6
)

// logHeapSites logs the biggest allocation sites by bytes still reachable,
// from the process's own heap profile. at says when ("peak" mid-run, "end"),
// viewers the audience then. A heap that grew while the audience shrank is
// retention; one that only peaks is in-flight work, and the peak profile is
// the only one that sees it.
func (r *Runner) logHeapSites(at string, viewers, n int) {
	sites, total := heapInUseTop(n)
	if len(sites) == 0 {
		return
	}
	// Handlers still alive are responses held in memory: in-flight work, as
	// opposed to a cache.
	serving, goroutines := goroutinesThrough("hlsVODServe")
	r.logger.Info("loadtest: heap in use", "at", at, "viewers", viewers, "total_mb", total/(1<<20),
		"sites", len(sites), "goroutines", goroutines, "goroutines_serving_media", serving)
	for i, h := range sites {
		r.logger.Info("loadtest: heap site",
			"at", at,
			"rank", i+1,
			"mb", h.Bytes/(1<<20),
			"share_pct", int(float64(h.Bytes)*100/float64(max(total, 1))),
			"func", h.Func,
			"file", h.File,
			"line", h.Line,
			"via", h.Via,
			"chain", h.Chain,
		)
	}
}

func (r *Runner) finish(report Report) {
	args := []any{
		"scenario", report.Scenario,
		"mode", report.Mode,
		"sustained_viewers", report.SustainedViewers,
		"stop_reason", string(report.StopReason),
		"stop_detail", report.StopDetail,
		"ttff_ms_p50", report.TTFFMsP50,
		"ttff_ms_p95", report.TTFFMsP95,
		"segment_ms_p50", report.SegmentMsP50,
		"segment_ms_p95", report.SegmentMsP95,
		"segment_slo_ms", report.SegmentSLOMs,
		"samples", report.Samples,
		"replayed_title_viewers", report.ReplayedTitleViewers,
		"disk_read_starved", report.DiskReadStarved,
		"storage_fs_type", report.StorageFSType,
		"storage_opaque", report.StorageOpaque,
		// Whether the library was being evicted from the page cache throughout.
		// A warm and a cold run of the same box are two different answers, and a
		// log line that doesn't say which one this was invites comparing them.
		"cold_cache", report.ColdCache,
		"seed", report.Seed,
		"range_low", report.RangeLow,
		"range_high", report.RangeHigh,
		"limiter", report.Limiter,
		"limiter_location", report.LimiterLocation,
		"advice", report.Advice,
		"endpoint", report.Endpoint,
		"via_proxy", report.ViaProxy,
		"skipped_candidates", report.SkippedCandidates,
		"duration_ms", report.EndedAt.Sub(report.StartedAt).Milliseconds(),
		"cpu_pct_avg", int(report.Resources.CPUPercentAvg),
		"cpu_pct_peak", int(report.Resources.CPUPercentPeak),
		// The whole machine beside the container: what runs outside it (a FUSE
		// pool, a VM host) and the time its cores spent waiting on the storage.
		"machine_cpu_pct_avg", int(report.Resources.MachineCPUPercentAvg),
		"machine_iowait_pct_avg", int(report.Resources.MachineIOWaitPercentAvg),
		"machine_iowait_pct_peak", int(report.Resources.MachineIOWaitPercentPeak),
		// The server process alone, beside the container total below.
		"process_rss_mb", report.Resources.ProcessRSSBytesAvg / (1 << 20),
		// The server's ANONYMOUS memory - what it genuinely holds. The page cache
		// of the films is reported apart (mem_cache_mb) and is not consumption:
		// the kernel hands it straight back. Conflating the two once reported
		// 4.3 GB "used" by a packager measured at under a megabyte per viewer.
		"mem_used_mb", report.Resources.MemUsedBytesAvg / (1 << 20),
		"mem_cache_mb", report.Resources.MemCacheBytesAvg / (1 << 20),
		"mem_limit_mb", report.Resources.MemLimitBytes / (1 << 20),
		// How much of the CPU above was the load GENERATOR rather than the server.
		// Unmeasured means everything was charged to the server (the pessimistic
		// reading), which the operator deserves to know.
		"cpu_harness_pct", int(report.HarnessCPUFraction * 100),
		"cpu_harness_measured", report.HarnessCPUMeasured,
		// Two amplifications, because they have different fixes: what the DISK
		// delivered per byte served, and what the CODE asked for. A gap between
		// them is the kernel reading ahead, not a greedy packager.
		"read_amplification_disk", report.ReadAmplification,
		"read_amplification_app", report.AppReadAmplification,
		"read_amplification_app_copy", report.AppCopyReadAmplification,
		"app_read_mib_per_sec", report.Resources.AppReadBytesPerSecAvg / (1 << 20),
		"app_read_measured", report.AppReadMeasured,
		// The disk figure is the machine's block counters summed over the devices
		// the library was mapped to (see disk_device lines): other readers of
		// those disks count too, and "not measured" means no device was mapped.
		"disk_read_measured", report.DiskReadMeasured,
		"disk_ceiling_at_readers", report.DiskCeilingAtReaders,
		"disk_at_audience_mbps", report.DiskReadBytesPerSecAtAudience * 8 / 1e6,
		// Named for the unit it actually carries: this one is MEBIbytes, while
		// served/ceiling below are megaBITS. Mixing the two silently is how a
		// 4x read amplification hides in plain sight in a log line.
		"disk_read_mib_per_sec", report.Resources.DiskReadBytesPerSecAvg / (1 << 20),
		"media_read_ceiling_mbps", report.DiskReadBytesPerSecCeiling * 8 / 1e6,
		"slowest_disk_mbps", report.SlowestDiskBytesPerSec * 8 / 1e6,
		"disks_probed", report.DisksProbed,
		// The server's own Go runtime over the sustained tier: heap the collector
		// found reachable, GOMEMLIMIT, and the share of CPU spent collecting. A
		// latency verdict with a high gc_cpu figure is the collector, not the disk.
		"go_heap_live_mb_avg", report.Resources.GoHeapLiveBytesAvg / (1 << 20),
		"go_heap_live_mb_max", report.Resources.GoHeapLiveBytesMax / (1 << 20),
		"go_memlimit_mb", report.Resources.GoMemLimitBytes / (1 << 20),
		"go_gc_cpu_pct_avg", int(report.Resources.GoGCCPUPercentAvg),
		"go_gc_cpu_pct_peak", int(report.Resources.GoGCCPUPercentPeak),
		"served_mbps", report.Resources.ServedBytesPerSecAvg * 8 / 1e6,
	}
	// The location-to-device mapping was logged when it was resolved, at the
	// run's start; the verdict below names the device by that mapping.
	if v := report.DiskVerdict; v.Device != "" {
		r.logger.Info("loadtest: disk verdict",
			"tier", max(report.BreakViewers, report.SustainedViewers),
			"device", v.Device,
			"saturated", v.Saturated,
			"await_ms", int(v.AwaitMs),
			"await_baseline_ms", int(v.AwaitBaselineMs),
			"await_ms_peak", int(v.AwaitMsPeak),
			"queue_depth", fmt.Sprintf("%.1f", v.QueueDepth),
			"util_pct", int(v.UtilPct),
			"iowait_pct", int(v.IOWaitPct),
		)
	}
	if report.HasPerViewerCost {
		args = append(args,
			"per_viewer_cpu_pct", int(report.PerViewerCost.CPUPercentAvg),
			"per_viewer_mem_mb", report.PerViewerCost.MemUsedBytesAvg/(1<<20),
			"per_viewer_disk_read_kbps", report.PerViewerCost.DiskReadBytesPerSecAvg/(1<<10),
			"per_viewer_served_mbps", report.PerViewerCost.ServedBytesPerSecAvg*8/1e6,
		)
	}
	for _, vt := range sortedKeys(report.ViewerMix) {
		args = append(args, "mix_"+vt, report.ViewerMix[vt])
	}
	for _, vt := range sortedKeys(report.SegmentMsP95ByType) {
		args = append(args, "segment_ms_p95_"+vt, report.SegmentMsP95ByType[vt])
	}
	// Which disk each part of the audience sat on, and how busy every physical
	// drive was while it did. Only a pooled mount fills these in: on it the
	// kernel counts one disk where there are several.
	for _, b := range report.PoolBranches {
		r.logger.Info("loadtest: pool branch", "branch", b.Branch, "viewers", b.Viewers)
	}
	for _, d := range report.Resources.Disks {
		r.logger.Info("loadtest: disk activity",
			"device", d.Device,
			"util_pct_avg", int(d.UtilPctAvg),
			"util_pct_peak", int(d.UtilPctPeak),
			"read_mib_per_sec", d.ReadBytesPerSecAvg/(1<<20),
			"read_mib_per_sec_peak", d.ReadBytesPerSecPeak/(1<<20),
			"await_ms", int(d.AwaitMsAvg),
			"await_ms_peak", int(d.AwaitMsPeak),
			"queue_depth", fmt.Sprintf("%.1f", d.QueueDepthAvg),
		)
	}
	// The capacity at the break: what each disk delivered under the lowest
	// audience that broke. The headcount depends on the draw; this does not.
	for _, d := range report.BreakResources.Disks {
		r.logger.Info("loadtest: disk at break",
			"viewers", report.BreakViewers,
			"device", d.Device,
			"mbps", d.ReadBytesPerSecAvg*8/1e6,
			"mbps_peak", d.ReadBytesPerSecPeak*8/1e6,
			"await_ms", int(d.AwaitMsAvg),
			"util_pct", int(d.UtilPctAvg),
		)
	}

	// Who holds the memory the run ends with, and where the requests still
	// alive after every viewer left are parked.
	r.logHeapSites("end", 0, heapSitesLogged)
	for _, w := range waitSitesThrough("hlsVODServe", mediaWaitSitesLogged) {
		r.logger.Info("loadtest: media request parked", "count", w.Count, "at", w.At)
	}

	// A single flat-attribute line is deliberate: an operator can drive and
	// read back a whole run with curl + `docker logs`, no admin panel
	// required.
	r.logger.Info("loadtest: report", args...)

	// The climb itself, one line per audience size. The panel shows this as a
	// table; the logs keep it too, because the SHAPE of the per-viewer cost down
	// the rows is what says whether the server was still scaling when it stopped -
	// and that is the question a single headline figure can never answer.
	for _, t := range report.Tiers {
		r.logger.Info("loadtest: tier cost",
			"viewers", t.Viewers,
			"cpu_pct", int(t.CPUPercent),
			"machine_cpu_pct", int(t.MachineCPUPercent),
			"machine_iowait_pct", int(t.MachineIOWaitPct),
			"mem_mb", t.MemUsedBytes/(1<<20),
			"process_rss_mb", t.ProcessRSSBytes/(1<<20),
			"disk_read_mib_per_sec", t.DiskReadBytesPerSec/(1<<20),
			"served_mbps", t.ServedBytesPerSec*8/1e6,
			"go_heap_live_mb", t.GoHeapLiveBytes/(1<<20),
			"go_gc_cpu_pct", int(t.GoGCCPUPercent),
			"samples", t.Samples,
		)
	}
	// The grid the answer was read from: each size, its windows and passes.
	for _, g := range report.Grid {
		r.logger.Info("loadtest: grid",
			"viewers", g.Viewers, "windows", g.Windows, "passed", g.Passed, "held", g.Held, "reason", string(g.Reason),
			"cpu_pct", int(g.Resources.CPUPercentAvg), "process_rss_mb", g.Resources.ProcessRSSBytesAvg/(1<<20),
			"disk_read_mbps", g.Resources.DiskReadBytesPerSecAvg*8/1e6, "served_mbps", g.Resources.ServedBytesPerSecAvg*8/1e6)
	}
	// Who the retained audience was, by disk and bitrate quarter.
	if len(report.Strata) > 0 {
		args := []any{"viewers", report.SustainedViewers}
		for _, st := range report.StrataByDisk {
			args = append(args, "disk:"+st.Stratum, st.Viewers)
		}
		for _, st := range report.StrataByBand {
			args = append(args, "band:"+st.Stratum, st.Viewers)
		}
		r.logger.Info("loadtest: retained audience", args...)
	}
	// Every hold, broken ones included, with the p95 the verdict read: the
	// climb as it happened, which the per-tier table above summarises.
	for _, w := range report.Windows {
		r.logger.Info("loadtest: window",
			"viewers", w.Tier,
			"phase", w.Phase,
			"measured", w.Measured,
			"broke", w.Broke,
			"reason", string(w.Reason),
			"cpu_pct", int(w.Resources.CPUPercentAvg),
			"machine_cpu_pct", int(w.Resources.MachineCPUPercentAvg),
			"iowait_pct", int(w.Resources.MachineIOWaitPercentAvg),
			"served_mbps", w.Resources.ServedBytesPerSecAvg*8/1e6,
			"disk_read_mib_per_sec", w.Resources.DiskReadBytesPerSecAvg/(1<<20),
			"segment_ms_p50", w.SegmentMsP50,
			"segment_ms_p95", w.SegmentMsP95,
			"segment_ms_p95_scaled", w.SegmentMsP95Scaled,
			"segments", w.SegmentSamples,
			"ttff_ms_p95", w.TTFFMsP95,
			"disk", w.DiskVerdict.Device,
			"disk_await_ms", int(w.DiskVerdict.AwaitMs),
			"disk_saturated", w.DiskVerdict.Saturated,
			"seconds", int(w.EndedAt.Sub(w.StartedAt).Seconds()),
		)
	}

	r.mu.Lock()
	r.running = false
	r.cancelFn = nil
	r.status = Status{
		Running:    false,
		Phase:      "idle",
		Viewers:    0,
		Elapsed:    report.EndedAt.Sub(report.StartedAt),
		LastReport: &report,
	}
	r.mu.Unlock()
}
