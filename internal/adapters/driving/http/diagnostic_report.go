package httpapi

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
)

// The diagnostic an administrator attaches to a bug report. It is built from
// typed fields, never from log lines copied as they are: a value that comes
// from a log goes through one of the diag* filters below, which keep the
// shapes they know and drop the rest. ffmpeg's own words (they name files) are
// the one exception, and only when the administrator asks for them.

// diagnosticSchema is the version of the JSON layout.
const diagnosticSchema = 1

const (
	// diagnosticWindow is how far back the logs are read.
	diagnosticWindow = 14 * 24 * time.Hour
	// diagnosticMaxErrors bounds each error list. Each list is read on its
	// own, so one noisy kind does not push the others out.
	diagnosticMaxErrors = 50
)

// The log messages the diagnostic reads.
const (
	logPlaybackError  = "player-client: playback error reported"
	logTranscodeVideo = "hls: ffmpeg exited with error"
	logTranscodeAudio = "hls: ffmpeg audio-only exited with error"
	logRouteFailed    = "benchmark: HW route FAILED through the production builder - not routed to the GPU"
	logRouteReproof   = "benchmark: HW route failed its runtime re-proof"
)

// diagnosticLists are the log messages of each error list.
var diagnosticLists = []map[string]bool{
	{logPlaybackError: true},
	{logTranscodeVideo: true, logTranscodeAudio: true},
	{logRouteFailed: true, logRouteReproof: true},
}

type diagnosticReport struct {
	Schema      int       `json:"schema"`
	GeneratedAt time.Time `json:"generated_at"`
	// IncludesFFmpegOutput says whether ffmpeg's raw text is in the file.
	IncludesFFmpegOutput bool                  `json:"includes_ffmpeg_output"`
	Server               diagServer            `json:"server"`
	Host                 diagHost              `json:"host"`
	Calibration          *diagCalibration      `json:"calibration"`
	Hardware             diagHardware          `json:"hardware"`
	Errors               diagErrors            `json:"errors"`
	Media                map[string]*diagMedia `json:"media"`
}

type diagServer struct {
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	BuildDate     string `json:"build_date"`
	GoVersion     string `json:"go_version"`
	FFmpegVersion string `json:"ffmpeg_version"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

type diagHost struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	CPUModel          string `json:"cpu_model"`
	CPUs              int    `json:"cpus"`
	CPUBudget         int    `json:"cpu_budget"`
	MemoryBytes       int64  `json:"memory_bytes"`
	MemoryBudgetBytes int64  `json:"memory_budget_bytes"`
	WSL               bool   `json:"wsl"`
}

type diagCalibration struct {
	State                string                               `json:"state"`
	Reason               string                               `json:"reason,omitempty"`
	BenchmarkedAt        time.Time                            `json:"benchmarked_at"`
	ProbeVersion         int                                  `json:"probe_version"`
	PolicyVersion        int                                  `json:"policy_version"`
	HWMode               string                               `json:"hw_mode"`
	SoftwareMaxHeight    int                                  `json:"software_max_height"`
	SoftwareHDRMaxHeight int                                  `json:"software_hdr_max_height"`
	SoftwareAV1MaxHeight int                                  `json:"software_av1_max_height"`
	HWMaxHeight          int                                  `json:"hw_max_height"`
	HWBridgeMaxHeight    int                                  `json:"hw_bridge_max_height"`
	HWDemotedAt          time.Time                            `json:"hw_demoted_at,omitzero"`
	BenchSamples         []domaintranscoding.BenchRungSample  `json:"bench_samples"`
	DecodeSamples        []domaintranscoding.DecodeRungSample `json:"decode_samples"`
	RouteCosts           []routeCostView                      `json:"route_costs"`
}

type diagHardware struct {
	ActiveBackend    string            `json:"active_backend"`
	DetectedBackends []string          `json:"detected_backends"`
	Accelerators     []diagAccelerator `json:"accelerators"`
	// Fallbacks are the sessions that left the GPU since the server started.
	Fallbacks []apptranscoding.HWFallbackEvent `json:"fallbacks"`
	// ProbeFailures are the routes a benchmark or a re-proof refused.
	ProbeFailures []diagProbeFailure `json:"probe_failures"`
}

// diagAccelerator is HWBackendCap without its device path.
type diagAccelerator struct {
	Backend         string   `json:"backend"`
	Encodes         []string `json:"encodes"`
	Decodes         []string `json:"decodes"`
	Features        []string `json:"features"`
	Routes          []string `json:"routes"`
	FailedRoutes    []string `json:"failed_routes"`
	TenBit          bool     `json:"ten_bit"`
	Tonemap         bool     `json:"tonemap"`
	Overlay         bool     `json:"overlay"`
	HDR10Encode     bool     `json:"hdr10_encode"`
	Deinterlace     bool     `json:"deinterlace"`
	MaxHeight       int      `json:"max_height"`
	BridgeMaxHeight int      `json:"bridge_max_height"`
}

type diagProbeFailure struct {
	At           time.Time `json:"at"`
	Stage        string    `json:"stage"` // "benchmark" or "runtime"
	Backend      string    `json:"backend"`
	Route        string    `json:"route"`
	Codec        string    `json:"codec,omitempty"`
	Class        string    `json:"class"`
	FFmpegOutput string    `json:"ffmpeg_output,omitempty"`
}

type diagErrors struct {
	Since time.Time `json:"since"`
	// LogsRead is false when the log directory could not be read: empty lists
	// then mean "unknown", not "no error".
	LogsRead bool `json:"logs_read"`
	// LogsTruncated says a list stopped at the read budget before the start
	// of the window: older errors may be missing from it.
	LogsTruncated bool                 `json:"logs_truncated"`
	Playback      []diagPlaybackError  `json:"playback"`
	Transcode     []diagTranscodeError `json:"transcode"`
}

type diagPlaybackError struct {
	At time.Time `json:"at"`
	// Media is a key of the report's media table, never the item's own id.
	Media           string   `json:"media,omitempty"`
	Type            string   `json:"type"`
	Detail          string   `json:"detail,omitempty"`
	Fatal           bool     `json:"fatal"`
	Code            int      `json:"code,omitempty"`
	Device          string   `json:"device"`
	PositionSec     int      `json:"position_sec"`
	PlayMethod      string   `json:"play_method,omitempty"`
	Renderer        string   `json:"renderer,omitempty"`
	Decoder         string   `json:"decoder,omitempty"`
	Mime            string   `json:"mime,omitempty"`
	Codecs          string   `json:"codecs,omitempty"`
	Width           int      `json:"width,omitempty"`
	Height          int      `json:"height,omitempty"`
	FormatSupported string   `json:"format_supported,omitempty"`
	ErrorCode       string   `json:"error_code,omitempty"`
	Causes          []string `json:"causes,omitempty"`
}

type diagTranscodeError struct {
	At           time.Time `json:"at"`
	Media        string    `json:"media,omitempty"`
	Kind         string    `json:"kind"` // "video" or "audio"
	Class        string    `json:"class"`
	Exit         string    `json:"exit"`
	Backend      string    `json:"backend,omitempty"`
	Codec        string    `json:"codec,omitempty"`
	FFmpegOutput string    `json:"ffmpeg_output,omitempty"`
}

// diagMedia is what the file is, not which one it is.
type diagMedia struct {
	Known      bool   `json:"known"`
	Container  string `json:"container,omitempty"`
	VideoCodec string `json:"video_codec,omitempty"`
	AudioCodec string `json:"audio_codec,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

// The shapes a logged value may have. A name, a title, a path or an address
// matches none of them.
var (
	diagIdentRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	// An error identifier ends on a word that says so, set off as a word of
	// its own: "bufferAppendError", "fragLoadTimeOut", "ERROR_CODE_DECODING_FAILED".
	// A lone word that only holds one ("Stallone", "Terror") is not taken.
	diagErrorWordRe = regexp.MustCompile(`[a-z0-9](Error|Exception|Timeout|TimeOut|Stall|Stalled|Exceeded|Failed|Unsupported|Hole|Nudge)$`)
	diagErrorCodeRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*_(ERROR|EXCEPTION|TIMEOUT|STALL|STALLED|EXCEEDED|FAILED|UNSUPPORTED)(_[A-Z0-9]+)*$|^ERROR(_[A-Z0-9]+)+$`)
	// A transcode stopped by a signal was killed, whatever its last words.
	diagKilledRe      = regexp.MustCompile(`^signal: (killed|terminated|interrupt)`)
	diagDecoderRe     = regexp.MustCompile(`(?i)^(c2|omx)\.[a-z0-9_.-]{1,80}$`)
	diagMimeRe        = regexp.MustCompile(`^(video|audio|text|application)/[A-Za-z0-9.+-]{1,60}$`)
	diagCodecsRe      = regexp.MustCompile(`^(avc[13]|hvc1|hev1|dvh[1e]|dva[1v]|av01|vp0?[89]|mp4a|ac-3|ec-3|ac-4|dts[cehlx-]|opus|flac|mp4v|alac|fLaC|Opus)(\.[A-Za-z0-9]{1,12}){0,9}$`)
	diagRouteRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9_:+-]{0,63}$`)
	diagExceptionRe   = regexp.MustCompile(`^(?:[A-Za-z_$][A-Za-z0-9_$]*\.)*([A-Za-z][A-Za-z0-9_$]*(?:Exception|Error))(?:$|[:\s(])`)
	diagExitRe        = regexp.MustCompile(`(exit status \d{1,3}|signal: [a-z ]{1,24})`)
	diagContainerRe   = regexp.MustCompile(`^[a-z0-9_,]{1,40}$`)
	diagKnownMethods  = []string{"direct_play", "direct_stream", "transcode", "offline"}
	diagKnownRenderer = []string{"video", "audio", "text"}
)

// diagErrorName keeps an error identifier ("bufferAppendError",
// "ERROR_CODE_DECODING_FAILED") and drops anything else.
func diagErrorName(s string) string {
	s = strings.TrimSpace(s)
	if diagIdentRe.MatchString(s) && (diagErrorWordRe.MatchString(s) || diagErrorCodeRe.MatchString(s)) {
		return s
	}
	return ""
}

// diagCause keeps the class name of a cause ("...DecoderInitializationException")
// and drops its message, which can name the file.
func diagCause(s string) string {
	if m := diagExceptionRe.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return m[1]
	}
	return ""
}

func diagMatch(re *regexp.Regexp, s string) string {
	if s = strings.TrimSpace(s); re.MatchString(s) {
		return s
	}
	return ""
}

func diagOneOf(known []string, s string) string {
	if s = strings.ToLower(strings.TrimSpace(s)); slices.Contains(known, s) {
		return s
	}
	return ""
}

// diagCodecList keeps the known codec strings of a comma-separated list.
func diagCodecList(s string) string {
	var kept []string
	for c := range strings.SplitSeq(s, ",") {
		if c = diagMatch(diagCodecsRe, c); c != "" {
			kept = append(kept, c)
		}
	}
	return strings.Join(kept, ",")
}

func diagInt(m map[string]any, key string) int {
	v, _ := m[key].(float64)
	return int(v)
}

// diagMediaTable hands out "media-1", "media-2"... so two errors on the same
// file can be told to be so without saying which file it is.
type diagMediaTable struct {
	labels map[string]string
	order  []string
}

func (t *diagMediaTable) label(id string) string {
	if id == "" {
		return ""
	}
	if l, ok := t.labels[id]; ok {
		return l
	}
	if t.labels == nil {
		t.labels = map[string]string{}
	}
	l := fmt.Sprintf("media-%d", len(t.labels)+1)
	t.labels[id] = l
	t.order = append(t.order, id)
	return l
}

// failureClassifier names why ffmpeg stopped from its exit error and its text.
type failureClassifier func(exit error, stderr string) domaintranscoding.FailureClass

// diagnosticSources is what the report is built from. Every one is optional.
type diagnosticSources struct {
	server      func() diagServer
	host        func() diagHost
	calibration calibrationSvc
	media       func(ctx context.Context, id string) *diagMedia
	classify    failureClassifier
	logDir      string
	now         func() time.Time
}

func (s diagnosticSources) build(ctx context.Context, withFFmpeg bool) diagnosticReport {
	now := s.now().UTC()
	r := diagnosticReport{
		Schema: diagnosticSchema, GeneratedAt: now, IncludesFFmpegOutput: withFFmpeg,
		Server: s.server(), Host: s.host(),
		Hardware: diagHardware{
			DetectedBackends: []string{}, Accelerators: []diagAccelerator{},
			Fallbacks: []apptranscoding.HWFallbackEvent{}, ProbeFailures: []diagProbeFailure{},
		},
		Errors: diagErrors{
			Since: now.Add(-diagnosticWindow), Playback: []diagPlaybackError{}, Transcode: []diagTranscodeError{},
		},
		Media: map[string]*diagMedia{},
	}
	if s.calibration != nil {
		fillCalibration(&r, s.calibration)
	}
	var table diagMediaTable
	s.fillErrors(&r, &table, withFFmpeg)
	for _, id := range table.order {
		m := &diagMedia{}
		if s.media != nil {
			if found := s.media(ctx, id); found != nil {
				m = found
			}
		}
		r.Media[table.labels[id]] = m
	}
	return r
}

func fillCalibration(r *diagnosticReport, svc calibrationSvc) {
	c := svc.Current().EncodeCapability
	st := svc.Status()
	r.Calibration = &diagCalibration{
		State: st.State, Reason: st.Reason,
		BenchmarkedAt: c.BenchmarkedAt, ProbeVersion: c.ProbeVersion, PolicyVersion: c.PolicyVersion,
		HWMode:            string(svc.HWMode()),
		SoftwareMaxHeight: c.SoftwareMaxHeight, SoftwareHDRMaxHeight: c.SoftwareHDRMaxHeight,
		SoftwareAV1MaxHeight: c.SoftwareAV1MaxHeight,
		HWMaxHeight:          c.HWMaxHeight, HWBridgeMaxHeight: c.HWBridgeMaxHeight, HWDemotedAt: c.HWDemotedAt,
		BenchSamples: orEmpty(c.BenchSamples), DecodeSamples: orEmpty(c.DecodeSamples),
		RouteCosts: orEmpty(routeCostViews(c)),
	}
	r.Hardware.ActiveBackend = c.HWBackend
	r.Hardware.DetectedBackends = orEmpty(c.DetectedBackends)
	r.Hardware.Fallbacks = orEmpty(svc.RecentFallbacks())
	for _, b := range c.BackendCaps() {
		r.Hardware.Accelerators = append(r.Hardware.Accelerators, diagAccelerator{
			Backend: b.Backend, Encodes: orEmpty(b.Codecs), Decodes: orEmpty(b.DecodeCodecs),
			Features: orEmpty(b.Features), Routes: orEmpty(b.Routes), FailedRoutes: orEmpty(b.FailedRoutes),
			TenBit: b.HW10Bit, Tonemap: b.HWTonemap, Overlay: b.HWOverlay, HDR10Encode: b.HWHDR10Encode,
			Deinterlace: b.HWDeinterlace, MaxHeight: b.MaxHeight, BridgeMaxHeight: b.BridgeMaxHeight,
		})
	}
}

// orEmpty writes an empty list as [] rather than null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s diagnosticSources) fillErrors(r *diagnosticReport, table *diagMediaTable, withFFmpeg bool) {
	for _, msgs := range diagnosticLists {
		res, err := searchLogs(s.logDir, logSearchFilter{Msgs: msgs, Since: r.Errors.Since, Limit: diagnosticMaxErrors})
		if err != nil {
			return
		}
		r.Errors.LogsRead = true
		r.Errors.LogsTruncated = r.Errors.LogsTruncated || res.Truncated
		s.sortErrors(r, table, res.Entries, withFFmpeg)
	}
}

func (s diagnosticSources) sortErrors(r *diagnosticReport, table *diagMediaTable, entries []logSearchEntry, withFFmpeg bool) {
	for _, e := range entries {
		switch e.Msg {
		case logPlaybackError:
			if len(r.Errors.Playback) < diagnosticMaxErrors {
				r.Errors.Playback = append(r.Errors.Playback, playbackErrorOf(e, table))
			}
		case logTranscodeVideo, logTranscodeAudio:
			if len(r.Errors.Transcode) < diagnosticMaxErrors {
				r.Errors.Transcode = append(r.Errors.Transcode, s.transcodeErrorOf(e, table, withFFmpeg))
			}
		case logRouteFailed, logRouteReproof:
			if len(r.Hardware.ProbeFailures) < diagnosticMaxErrors {
				r.Hardware.ProbeFailures = append(r.Hardware.ProbeFailures, s.probeFailureOf(e, withFFmpeg))
			}
		}
	}
}

func playbackErrorOf(e logSearchEntry, table *diagMediaTable) diagPlaybackError {
	f := e.Fields
	fatal, _ := f["fatal"].(bool)
	out := diagPlaybackError{
		At: e.at, Media: table.label(e.MediaID),
		Type: diagMatch(diagIdentRe, strField(f, "type")), Detail: diagErrorName(strField(f, "details")),
		Fatal: fatal, Code: diagInt(f, "code"), Device: appqoe.DeviceClass(strField(f, "device")),
		PositionSec: diagInt(f, "pos_sec"),
	}
	d, ok := f["diag"].(map[string]any)
	if !ok {
		return out
	}
	out.PlayMethod = diagOneOf(diagKnownMethods, strField(d, "play_method"))
	out.Renderer = diagOneOf(diagKnownRenderer, strField(d, "renderer"))
	out.Decoder = diagMatch(diagDecoderRe, strField(d, "decoder"))
	out.Mime = diagMatch(diagMimeRe, strField(d, "mime"))
	out.Codecs = diagCodecList(strField(d, "codecs"))
	out.Width, out.Height = diagInt(d, "width"), diagInt(d, "height")
	out.FormatSupported = diagFormatSupport(strField(d, "format_supported"))
	out.ErrorCode = diagErrorName(strField(d, "error_code"))
	causes, _ := d["causes"].([]any)
	for _, c := range causes {
		if text, ok := c.(string); ok {
			if name := diagCause(text); name != "" {
				out.Causes = append(out.Causes, name)
			}
		}
	}
	return out
}

// diagFormatSupport keeps a player's one-word answer on a format.
func diagFormatSupport(s string) string {
	return diagOneOf([]string{"yes", "no", "handled", "no_exceeds_capabilities", "no_unsupported_drm", "no_unsupported_type", "no_unsupported_subtype"}, s)
}

func (s diagnosticSources) class(exit, stderr string) string {
	// The classifier knows a kill only from the process state, which a log
	// line no longer carries.
	if diagKilledRe.MatchString(diagExitRe.FindString(exit)) {
		return string(domaintranscoding.FailureCancelled)
	}
	if s.classify == nil {
		return string(domaintranscoding.FailureUnknown)
	}
	return string(s.classify(errors.New(exit), stderr))
}

func (s diagnosticSources) transcodeErrorOf(e logSearchEntry, table *diagMediaTable, withFFmpeg bool) diagTranscodeError {
	exit, stderr := strField(e.Fields, "err"), strField(e.Fields, "stderr_tail")
	out := diagTranscodeError{
		At: e.at, Media: table.label(e.MediaID), Kind: "video",
		Class: s.class(exit, stderr), Exit: diagExitRe.FindString(exit),
		Backend: diagMatch(diagRouteRe, strField(e.Fields, "backend")), Codec: diagMatch(diagRouteRe, strField(e.Fields, "codec")),
	}
	if e.Msg == logTranscodeAudio {
		out.Kind = "audio"
	}
	if withFFmpeg {
		out.FFmpegOutput = stderr
	}
	return out
}

func (s diagnosticSources) probeFailureOf(e logSearchEntry, withFFmpeg bool) diagProbeFailure {
	stderr := strField(e.Fields, "stderr_tail")
	out := diagProbeFailure{
		At: e.at, Stage: "benchmark",
		Backend: diagMatch(diagRouteRe, strField(e.Fields, "backend")), Route: diagMatch(diagRouteRe, strField(e.Fields, "route")),
		Codec: diagMatch(diagRouteRe, strField(e.Fields, "codec")), Class: s.class("exit status 1", stderr),
	}
	if e.Msg == logRouteReproof {
		out.Stage = "runtime"
	}
	if withFFmpeg {
		out.FFmpegOutput = stderr
	}
	return out
}
