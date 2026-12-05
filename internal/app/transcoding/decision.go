package transcoding

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/eveyproject/evey/internal/pkg/hdr"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"go.opentelemetry.io/otel/attribute"
)

// StreamSpec is the lean value object the playback-decision pipeline operates
// on. It carries only the stream metadata the algorithm actually inspects
// (codec, dimensions, channels, bitrate, HDR, default flag) and decouples
// decision.go from the much larger library.MediaStream entity. The conversion
// from library.MediaStream happens once at the entry point of
// MakePlaybackDecisionWithPrefs via toStreamSpecs; every internal evaluator
// then consumes StreamSpec.
type StreamSpec struct {
	Type     string // "video" | "audio" | "subtitle"
	Codec    string
	Width    *int
	Height   *int
	HDRType  *string
	Channels *int
	// SampleRate (Hz) of an audio track: a copy keeps it, see evaluateAudio.
	SampleRate *int
	Bitrate    *int64
	IsDefault  bool
	// Commentary marks a director/cast commentary audio track. The auto-selection
	// (selectedAudioSpec) prefers a non-commentary default over a commentary default
	// when both exist; an explicit AudioTrack selection always wins regardless.
	Commentary bool
	// BitDepth / PixelFormat / DoViProfile gate what a client can DECODE beyond
	// the codec name: 10-bit H.264, 4:2:2, or a Dolby Vision RPU it cannot read.
	BitDepth    *int
	PixelFormat *string
	DoViProfile *int
	// DoViBLCompat is the base layer's signal compatibility (1 and 6: HDR10).
	DoViBLCompat *int
	Level        *int
	// FrameRate of a video track, nil when the prober did not read one.
	FrameRate *float64
	// Interlaced is the prober's scan verdict (library.ScanInterlaced).
	Interlaced bool
	// External marks a subtitle sidecar file: ffmpeg burns from the video's own
	// streams, so a sidecar is never burnt; a picture sidecar is drawn by the
	// player.
	External bool
}

// toStreamSpecs adapts the persistence-flavored library.MediaStream slice
// into the lean StreamSpec slice the decision pipeline consumes. Keeping this
// adapter at the package boundary lets the public API stay backward-compatible
// (call sites still pass []*library.MediaStream) while the internal logic only
// depends on the value object.
func toStreamSpecs(streams []*library.MediaStream) []StreamSpec {
	out := make([]StreamSpec, 0, len(streams))
	hasRealVideo := library.HasRealVideoStream(streams)
	for _, s := range streams {
		if s == nil {
			continue
		}
		// A cover-art track (PNG/MJPEG "video" next to the real picture) is not
		// something the client has to decode: judging it as video flagged
		// "video_codec_unsupported" and transcoded a copyable H.264 film
		// (prod). Older scans still store such tracks, so the
		// decision filters them itself rather than trusting the prober.
		if library.IsCoverArtStream(s, hasRealVideo) {
			continue
		}
		// MediaStream.HDRType is never populated by the prober (it stores
		// color_space only), so derive it from the colour metadata via the same
		// hdr.DetectHDR the tonemap path uses - one source of truth. Without this
		// the decision's HDR branch never fires and an HDR title is never seen as
		// HDR (so an HDR-capable client never gets the HDR-aware direct-play/
		// tonemap path).
		hdrType := s.HDRType
		if s.StreamType == library.StreamTypeVideo {
			if info := hdr.DetectHDR([]hdr.VideoStream{s}); info.IsHDR {
				t := info.Type
				hdrType = &t
			}
		}
		out = append(out, StreamSpec{
			Type:         string(s.StreamType),
			Codec:        s.Codec,
			Width:        s.Width,
			Height:       s.Height,
			HDRType:      hdrType,
			Channels:     s.Channels,
			SampleRate:   s.SampleRate,
			Bitrate:      s.Bitrate,
			IsDefault:    s.IsDefault,
			Commentary:   s.IsCommentary(),
			BitDepth:     s.BitDepth,
			PixelFormat:  s.PixelFormat,
			DoViProfile:  s.DoViProfile,
			DoViBLCompat: s.DoViBLCompat,
			Level:        s.Level,
			FrameRate:    s.Framerate,
			Interlaced:   s.ScanType() == library.ScanInterlaced,
			External:     s.IsExternal,
		})
	}
	return out
}

// TranscodingPreferences are client-side playback prefs persisted in
// profile.preferences (JSONB) and enforced by the server when computing
// PlaybackDecision.
//
// Empty / zero values mean "auto" (use existing defaults). MaxBitrateKbps is
// the baseline cap; MaxBitrateCellularKbps overrides it when NetworkType ==
// "cellular" and is > 0 (lets mobile clients save data on cellular).
//
// AudioLanguages and Locale drive server-side default audio track selection:
// when the client does not specify an explicit audioTrack query param, the
// handler picks the first audio track whose language matches the preference
// list (AudioLanguages → Locale → server language → IsDefault flag → 0).
// These fields come from profile.audio_languages / profile.locale (not the
// JSONB preferences map) and are injected by the HTTP layer before the
// fingerprint is computed.
type TranscodingPreferences struct {
	PreferredVideoCodec string // "", "auto", or e.g. "h264", "hevc", "av1"
	PreferredAudioCodec string // "", "auto", or e.g. "aac", "ac3", "eac3", "opus"
	MaxAudioChannels    int    // 0 = unlimited, 2 = force stereo, 6 = 5.1, etc.
	SubtitleBurnIn      string // "", "auto", "always", "never"
	// SubtitleBurnInTrack is the subtitle-relative index of the track the client
	// SELECTED for display (the Nth subtitle stream, matching ffmpeg's 0:s:N and
	// the `subtitleTrack` query param), or -1 when none is selected. The decision
	// burns - and so forces a video transcode - ONLY for this track when it is a
	// bitmap sub. Without it the decision would burn whenever ANY bitmap track
	// merely EXISTS, needlessly transcoding (and denying the copy/remux rung)
	// every Blu-ray rip even when the user plays with no subtitle. This is a
	// request-scoped field injected by the transport layer (like AudioLanguages /
	// Locale), not a profile pref - ParseTranscodingPreferences leaves it at the
	// -1 default.
	SubtitleBurnInTrack int
	// AudioTrack is the audio-relative index of the track the client actually
	// PLAYS (the Nth audio stream, matching ffmpeg's 0:a:N and the `audioTrack`
	// query param), or -1 to fall back to the container's default-flag track.
	// The audio decision (copy vs transcode) must be made on THIS track: the
	// default may be DTS while the user selects an AAC track (or vice-versa),
	// and judging the wrong track either re-encodes copyable audio or serves a
	// codec the client cannot decode. Request-scoped, injected by the transport
	// layer like SubtitleBurnInTrack; ParseTranscodingPreferences leaves it -1.
	AudioTrack int
	// WasmAudio: the client decodes AC-3/E-AC-3 itself. Request-scoped like
	// AudioTrack; it cannot ride the supported-codec list (MSE refuses those
	// codecs muxed), so it needs its own flag.
	WasmAudio bool
	// SourceNeedsRemux: the file is stored in one-track blocks (MediaFile.
	// NeedsRemux) - no player gets through the raw file, so the decision names
	// the reason (file_needs_remux) and routes every client to the HLS master,
	// where the typed 503 they all know how to show is met. Request-scoped,
	// injected by the caller from the media file, like SourceBitrateKbps.
	SourceNeedsRemux bool
	// SourceRefusesDirectPlay: the file's container is damaged, or a device's
	// demuxer already refused it (MediaFile.RefusesDirectPlay). Its tracks
	// still copy; only the raw file is never handed over (container_damaged).
	SourceRefusesDirectPlay bool
	// SourceBitrateKbps is the file's overall bitrate (size / duration), the
	// bitrate cap's fallback when the video stream carries none - an MKV
	// without a BPS tag probes 0 per stream, and a 70 Mb/s remux then sailed
	// under a 20 Mb/s cap as a copy. Request-scoped, injected by the caller.
	SourceBitrateKbps      int64
	MaxBitrateKbps         int
	MaxBitrateCellularKbps int
	NetworkType            string // "wifi" (default) or "cellular"
	// AudioLanguages is the ordered list of preferred audio track languages
	// for this profile (e.g. ["fr","en"]). Used only for default-track
	// resolution; does not affect codec or bitrate decisions.
	AudioLanguages []string
	// Locale is the UI locale of the profile (e.g. "fr", "en"). Used as a
	// lower-priority fallback when AudioLanguages is empty or yields no match.
	Locale string
}

// DefaultTranscodingPreferences returns the prefs of a profile that chose nothing.
// SubtitleBurnInTrack defaults to -1 ("no subtitle selected"): the zero value 0
// would otherwise mean "the first subtitle track is selected" and re-introduce
// burn-on-existence for every call site that doesn't inject an explicit selection.
func DefaultTranscodingPreferences() TranscodingPreferences {
	return TranscodingPreferences{
		SubtitleBurnInTrack: -1,
		AudioTrack:          -1,
	}
}

// EffectiveMaxBitrateKbps returns the bitrate cap to apply given the current
// network. Cellular cap is preferred only when explicitly set and smaller than
// the general cap (or when no general cap exists).
func (p TranscodingPreferences) EffectiveMaxBitrateKbps() int {
	if p.NetworkType == "cellular" && p.MaxBitrateCellularKbps > 0 {
		if p.MaxBitrateKbps <= 0 || p.MaxBitrateCellularKbps < p.MaxBitrateKbps {
			return p.MaxBitrateCellularKbps
		}
	}
	return p.MaxBitrateKbps
}

// NormalizeNetworkType is the ONE reading of a client's network hint, shared
// by GetStreamInfo (network_type) and the HLS master (?networkType): "cellular"
// is the only value that changes anything, everything else is Wi-Fi.
func NormalizeNetworkType(raw string) string {
	if raw == "cellular" {
		return "cellular"
	}
	return "wifi"
}

// ParseTranscodingPreferences extracts transcoding prefs from a profile.Preferences map.
// Missing keys keep the defaults (codec = auto). The allow_direct_play,
// allow_direct_stream and allow_transcoding keys older clients wrote are not
// read: turning off a play method only ever broke playback (a forced full
// transcode on a small host, or a title that could not play at all), and a
// profile that stored "false" must not stay stuck once the toggles are gone.
func ParseTranscodingPreferences(prefs map[string]string) TranscodingPreferences {
	tp := DefaultTranscodingPreferences()
	if prefs == nil {
		return tp
	}
	if v, ok := prefs["preferred_video_codec"]; ok {
		tp.PreferredVideoCodec = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := prefs["preferred_audio_codec"]; ok {
		tp.PreferredAudioCodec = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := prefs["max_audio_channels"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			tp.MaxAudioChannels = n
		}
	}
	if v, ok := prefs["subtitle_burn_in"]; ok {
		tp.SubtitleBurnIn = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := prefs["max_bitrate_kbps"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			tp.MaxBitrateKbps = n
		}
	}
	if v, ok := prefs["max_bitrate_cellular_kbps"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			tp.MaxBitrateCellularKbps = n
		}
	}
	return tp
}

func MakePlaybackDecision(
	ctx context.Context,
	streams []*library.MediaStream,
	containerFormat string,
	client transcoding.ClientProfile,
	maxBitrateKbps int,
	sourcePath ...string,
) *transcoding.PlaybackDecision {
	ctx, span := tracing.StartSpan(ctx, "app.transcoding.MakePlaybackDecision")
	defer span.End()
	span.SetAttributes(attribute.String("container.format", containerFormat))
	return MakePlaybackDecisionWithPrefs(ctx, streams, containerFormat, client, maxBitrateKbps, DefaultTranscodingPreferences(), sourcePath...)
}

// playabilityShadow is the optional mkvgo ops.Playability shadow comparer
// wired by SetPlayabilityShadow. nil (the default) makes the hook at the end
// of MakePlaybackDecisionWithPrefs an inert no-op - the decision engine above
// it is identical either way. See playability_shadow.go.
var playabilityShadow *PlayabilityShadow

// SetPlayabilityShadow wires (or, with nil, disables) the shadow comparison
// that runs after every MakePlaybackDecisionWithPrefs call for which a
// sourcePath was supplied. Call sites that don't pass sourcePath are
// unaffected either way - Observe no-ops on an empty path.
func SetPlayabilityShadow(s *PlayabilityShadow) {
	playabilityShadow = s
}

// MakePlaybackDecisionWithPrefs is the full entry point that also honors user prefs.
// MakePlaybackDecision delegates here with default (permissive) prefs for backward compat.
//
// The public signature still accepts []*library.MediaStream so the cascade of
// call sites (playback_handler.go and friends) stays untouched. Internally we
// convert once to []StreamSpec via toStreamSpecs and every evaluator below
// works on that lean VO - keeping the algorithm decoupled from the library
// entity it used to depend on field-by-field.
//
// sourcePath is variadic and OPTIONAL so every existing call site keeps
// compiling unmodified: passing the media file's path as the trailing
// argument opts that call site into the playability shadow comparison (see
// SetPlayabilityShadow); an absent or empty path leaves it a no-op.
func MakePlaybackDecisionWithPrefs(
	ctx context.Context,
	streams []*library.MediaStream,
	containerFormat string,
	client transcoding.ClientProfile,
	maxBitrateKbps int,
	prefs TranscodingPreferences,
	sourcePath ...string,
) *transcoding.PlaybackDecision {
	_, span := tracing.StartSpan(ctx, "app.transcoding.MakePlaybackDecisionWithPrefs")
	defer span.End()
	span.SetAttributes(
		attribute.String("container.format", containerFormat),
		attribute.Int("streams.count", len(streams)),
	)
	d := &transcoding.PlaybackDecision{
		PlayMethod:        "direct_play",
		VideoDecision:     "copy",
		AudioDecision:     "copy",
		SubtitleDecision:  "",
		TranscodeReasons:  []string{},
		ClientVideoCodecs: normalizedCodecList(client.VideoCodecs),
	}

	specs := toStreamSpecs(streams)

	// Apply cellular cap if the client signaled it: prefs.EffectiveMaxBitrateKbps
	// returns the cellular value when NetworkType=="cellular" and a cap is set.
	if cellCap := prefs.EffectiveMaxBitrateKbps(); cellCap > 0 && (maxBitrateKbps <= 0 || cellCap < maxBitrateKbps) {
		maxBitrateKbps = cellCap
	}
	effectiveMaxBitrate := resolveMaxBitrate(client.MaxBitrate, maxBitrateKbps)
	servedBitrate := servedBitrateBps(specs, prefs)

	// subIdx is the subtitle-relative index (0,1,2…) so it lines up with the
	// client's selection (prefs.SubtitleBurnInTrack) and ffmpeg's 0:s:N.
	subIdx := 0
	for i := range specs {
		s := specs[i]
		switch s.Type {
		case "video":
			evaluateVideo(d, s, client)
		case "subtitle":
			evaluateSubtitle(d, s, prefs, subIdx)
			subIdx++
		}
	}
	// Judge exactly the audio track the client will actually hear - the same
	// stream selectedAudioSpec serves (explicit selection, else the default-flag
	// track, else the first audio stream). Judging per-stream in the loop missed
	// the codec check entirely for a file with no default-flagged audio track:
	// none matched, the decision stayed "copy", and ffmpeg then served the first
	// (possibly undecodable, e.g. DTS) track raw.
	if sel := selectedAudioSpec(specs, prefs); sel != nil {
		evaluateAudio(d, *sel, client, prefs)
	}

	checkBitrate(d, servedBitrate, effectiveMaxBitrate)
	checkContainer(d, containerFormat, specs, client, firstOrEmpty(sourcePath))
	applyCodecPreferences(d, specs, client, prefs)
	applyAudioChannelTarget(d, specs, client, prefs)
	applySiblingAudioUndecodable(d, specs, client, prefs)
	applyNeedsRemux(d, prefs)
	applyContainerDamaged(d, prefs)
	// Last word on the audio verdict, and it must stay last: it reads the
	// reasons every pass above may have added to tell a direct play (raw file,
	// no packaging) from a segmented session (fMP4, passthrough set applies).
	applyPackagedAudioPassthrough(d, specs, client, prefs)
	resolvePlayMethod(d, client)
	applyDefaultBitrates(d)

	span.SetAttributes(
		attribute.String("decision.play_method", d.PlayMethod),
		attribute.String("decision.video", d.VideoDecision),
		attribute.String("decision.audio", d.AudioDecision),
	)

	// SHADOW MODE ONLY: observes mkvgo's independent ops.Playability verdict
	// against d, off this call's path (nil-safe, and Observe itself spawns a
	// detached goroutine) - never mutates d. See playability_shadow.go.
	if len(sourcePath) > 0 {
		playabilityShadow.Observe(ctx, sourcePath[0], d, client)
	}
	return d
}

func resolveMaxBitrate(clientMax int64, userCapKbps int) int64 {
	if userCapKbps > 0 && (clientMax == 0 || int64(userCapKbps) < clientMax) {
		return int64(userCapKbps)
	}
	return clientMax
}

// servedBitrateBps is what the line carries for THIS playback: the video
// stream plus the audio track the client will hear, never every track in the
// file (three unused dubs used to push a title over its cap). Without a probed
// video bitrate the file's overall bitrate stands in, audio included.
func servedBitrateBps(streams []StreamSpec, prefs TranscodingPreferences) int64 {
	var video int64
	for _, s := range streams {
		if s.Type == "video" {
			if s.Bitrate != nil && *s.Bitrate > 0 {
				video = *s.Bitrate
			}
			break
		}
	}
	if video <= 0 {
		return prefs.SourceBitrateKbps * 1000
	}
	if sel := selectedAudioSpec(streams, prefs); sel != nil && sel.Bitrate != nil && *sel.Bitrate > 0 {
		video += *sel.Bitrate
	}
	return video
}

func evaluateVideo(d *transcoding.PlaybackDecision, s StreamSpec, client transcoding.ClientProfile) {
	if !videoCodecSupported(client.VideoCodecs, s.Codec) {
		d.TranscodeReasons = append(d.TranscodeReasons, "video_codec_unsupported")
		d.VideoDecision = "transcode"
		d.VideoCodec = transcoding.DefaultVideoCodec
	}

	if s.Width != nil && client.MaxWidth > 0 && *s.Width > client.MaxWidth {
		d.TranscodeReasons = append(d.TranscodeReasons, "resolution_exceeded")
		d.VideoDecision = "transcode"
		d.MaxWidth = client.MaxWidth
	}
	if s.Height != nil && client.MaxHeight > 0 && *s.Height > client.MaxHeight {
		addReasonOnce(d, "resolution_exceeded")
		d.VideoDecision = "transcode"
		d.MaxHeight = client.MaxHeight
	}
	// The device's H.264 decoder stops below its general ceiling: an H.264
	// source above it is re-encoded (the ladder caps H.264 rungs at it; an
	// HEVC output, if the client decodes it, keeps MaxHeight).
	if s.Height != nil && client.MaxH264Height > 0 && normalizeVideoCodec(s.Codec) == "h264" && *s.Height > client.MaxH264Height {
		addReasonOnce(d, "resolution_exceeded")
		d.VideoDecision = "transcode"
	}

	if !pixelFormatPlayable(s.Codec, s.BitDepth, s.PixelFormat, client) {
		addReasonOnce(d, "pixel_format_unsupported")
		d.VideoDecision = "transcode"
	}
	if client.MaxH264Level > 0 && normalizeVideoCodec(s.Codec) == "h264" && h264NeededLevel(s) > client.MaxH264Level {
		addReasonOnce(d, "level_exceeded")
		d.VideoDecision = "transcode"
	}

	if s.HDRType != nil && *s.HDRType != "" {
		// Direct-play HDR only when the client signalled HDR support, and never
		// for Dolby Vision: direct-playing a DoVi stream to an HDR10-only
		// display renders wrong, and a dual-layer one plays on almost nothing.
		hdrType := strings.ToLower(*s.HDRType)
		isDolbyVision := strings.Contains(hdrType, "dolby") || strings.Contains(hdrType, "dovi")
		switch {
		case isDolbyVision && client.SupportsHDR && client.SupportsDolbyVision && DoViBaseLayerServable(s.Codec, s.DoViProfile, s.DoViBLCompat):
			// Profile 7 for a Dolby Vision client: the packager drops the
			// enhancement layer and rewrites each RPU, which leaves a profile
			// 8.1 stream over the same HDR10 base layer. Same copy verdict as
			// the base layer alone, same reason to keep the raw file off
			// direct play.
			addReasonOnce(d, reasonDoViProfile81Copy)
		case isDolbyVision && client.SupportsHDR && DoViBaseLayerServable(s.Codec, s.DoViProfile, s.DoViBLCompat):
			// Profile 7 over an HDR10 base layer: the packager drops the
			// enhancement layer and the RPU and serves the base layer's own
			// samples. The reason keeps the raw file off direct play (it still
			// carries both layers); the video keeps its copy verdict.
			addReasonOnce(d, reasonDoViBaseLayerCopy)
		case isDolbyVision && client.SupportsHDR && doViBaseLayerIsHDR10(s.DoViProfile):
			// Profile 7 (UHD Blu-ray): the base layer is plain HDR10. Re-encode it
			// as HEVC Main10 with the HDR kept instead of tone-mapping to SDR.
			addReasonOnce(d, reasonDoViBaseLayer)
			d.VideoDecision = "transcode"
		case !client.SupportsHDR || isDolbyVision:
			d.TranscodeReasons = append(d.TranscodeReasons, "hdr_tonemapping_needed")
			d.VideoDecision = "transcode"
		}
	}

	if d.VideoDecision == "transcode" && d.VideoCodec == "" {
		d.VideoCodec = transcoding.DefaultVideoCodec
	}
}

// h264NeededLevel is the level a decoder needs for this H.264 track: the
// header's, or the one its picture size at its frame rate calls for when that
// is higher (a 2160p60 stream labelled 5.1 needs 5.2). The rate counts only
// when the prober read it; 0 when neither is known.
func h264NeededLevel(s StreamSpec) int {
	level := 0
	if s.Level != nil {
		level = *s.Level
	}
	if s.Width != nil && s.Height != nil && s.FrameRate != nil && *s.FrameRate > 0 {
		level = max(level, transcoding.H264Level(*s.Width, *s.Height, levelFrameRate(s), 0, 0))
	}
	return level
}

// interlacedMaxFrameRate is the highest frame rate an interlaced format has
// (60i is 30 frames). An interlaced track reading above it was muxed one
// field per block and reports its field rate.
const interlacedMaxFrameRate = 30.0

// levelFrameRate is the rate the level limits count: frames, not fields. A
// field is half a frame's macroblocks, so a field rate halves to the frame
// rate the decoder actually carries.
func levelFrameRate(s StreamSpec) float64 {
	fps := *s.FrameRate
	if s.Interlaced && fps > interlacedMaxFrameRate+0.5 {
		return fps / 2
	}
	return fps
}

// addReasonOnce appends a transcode reason unless it is already recorded, so a
// stream that trips the same condition twice (e.g. both width and height over
// the client cap) lists the reason a single time.
// doViBaseLayerIsHDR10: profile 7 carries an HDR10 base layer any HEVC decoder
// plays once the enhancement layer is dropped. Profile 8.1 is already typed
// hdr10 upstream; profile 5 (IPTPQc2) never is.
// DoViBaseLayerServable reports a Dolby Vision track whose base layer the
// packager can serve alone as HDR10: HEVC profile 7 declaring an HDR10
// compatible base layer (compatibility 1, or 6 on a UHD Blu-ray).
func DoViBaseLayerServable(codec string, profile, blCompat *int) bool {
	if profile == nil || *profile != 7 || blCompat == nil || normalizeVideoCodec(codec) != "hevc" {
		return false
	}
	return *blCompat == 1 || *blCompat == 6
}

func doViBaseLayerIsHDR10(profile *int) bool {
	return profile != nil && *profile == 7
}

// pixelFormatPlayable: a client that declares its pixel formats
// (ClientProfile.PixelFormats) is judged on them. Otherwise the browser rule:
// browsers decode 8-bit 4:2:0 H.264 and up to 10-bit 4:2:0 HEVC/VP9/AV1, so
// Hi10P anime, 4:2:2 captures and 12-bit masters must transcode. Unknown
// depth/format (older probes) is trusted either way.
func pixelFormatPlayable(codec string, bitDepth *int, pixFmt *string, client transcoding.ClientProfile) bool {
	pf := ""
	if pixFmt != nil {
		pf = strings.ToLower(strings.TrimSpace(*pixFmt))
	}
	depth := 0
	if bitDepth != nil {
		depth = *bitDepth
	}
	if len(client.PixelFormats) > 0 {
		family := transcoding.SourcePixelFormat(pf, depth)
		return family == "" || client.DecodesPixelFormat(codec, family)
	}
	if pf != "" && !strings.HasPrefix(pf, "yuv420p") && !strings.HasPrefix(pf, "yuvj420p") && pf != "nv12" && pf != "p010le" {
		return false
	}
	switch normalizeVideoCodec(codec) {
	case "h264":
		return depth <= 8 && !strings.Contains(pf, "10") && !strings.Contains(pf, "12")
	case "hevc", "vp9", "av1":
		return depth <= 10 && !strings.Contains(pf, "12")
	}
	return true
}

func addReasonOnce(d *transcoding.PlaybackDecision, reason string) {
	if !containsReason(d.TranscodeReasons, reason) {
		d.TranscodeReasons = append(d.TranscodeReasons, reason)
	}
}

// evaluateAudio decides copy-vs-transcode for the audio stream the client will
// actually hear. The caller passes the already-selected stream (selectedAudioSpec:
// the explicit prefs.AudioTrack, else the default-flag track, else the first
// audio stream), so this only judges its codec and channel count - judging any
// other track would be wrong in both directions (a copyable selected track
// re-encoded, an unsupported served track copied raw).
func evaluateAudio(d *transcoding.PlaybackDecision, s StreamSpec, client transcoding.ClientProfile, prefs TranscodingPreferences) {
	// Served untouched for a client-side decode: neither the codec nor the
	// channel count is a reason to re-encode anything.
	if wasmAudioApplies(s, prefs) {
		d.AudioDecision = "wasm"
		// The wasm decoder reads an out-of-band rendition beside a video-only
		// master: the segmented session, never the raw file. Without a reason
		// an MP4 whose other tracks the browser decodes came out direct_play,
		// the player read the file, and the browser played its own default
		// track instead of the one picked (measured on the demo).
		addReasonOnce(d, reasonAudioDecodedInBrowser)
		return
	}
	if !audioCodecSupported(client.AudioCodecs, s.Codec) {
		d.TranscodeReasons = append(d.TranscodeReasons, "audio_codec_unsupported")
		d.AudioDecision = "transcode"
		d.AudioCodec = transcoding.DefaultAudioCodec
	}
	if s.Channels != nil && client.MaxAudioChannels > 0 && *s.Channels > client.MaxAudioChannels {
		d.TranscodeReasons = append(d.TranscodeReasons, "audio_channels_exceeded")
		d.AudioDecision = "transcode"
		if d.AudioCodec == "" {
			d.AudioCodec = transcoding.DefaultAudioCodec
		}
		d.MaxAudioChannels = client.MaxAudioChannels
	}
	// A copy keeps the source rate and players stop at 48 kHz (a 96 kHz AAC
	// was served at 96000). The re-encode resamples to 48 kHz.
	if s.SampleRate != nil && *s.SampleRate > maxCopiedAudioSampleRate {
		addReasonOnce(d, "audio_samplerate_exceeded")
		d.AudioDecision = "transcode"
		if d.AudioCodec == "" {
			d.AudioCodec = transcoding.DefaultAudioCodec
		}
	}
	// A layout the prober never measured cannot be held to the client's
	// channel ceiling: a 7.1 track would reach it untouched. The re-encode
	// sets the layout, under the lower of the client's and the profile's
	// ceilings: the variant URIs carry that folded ceiling as the client's, so
	// a master that held the client's alone sealed a fingerprint its own
	// variants never resolved to.
	if s.Channels == nil && (client.MaxAudioChannels > 0 || prefs.MaxAudioChannels > 0) {
		addReasonOnce(d, "audio_layout_unknown")
		d.AudioDecision = "transcode"
		if d.AudioCodec == "" {
			d.AudioCodec = transcoding.DefaultAudioCodec
		}
		ceiling := client.MaxAudioChannels
		if prefs.MaxAudioChannels > 0 && (ceiling == 0 || prefs.MaxAudioChannels < ceiling) {
			ceiling = prefs.MaxAudioChannels
		}
		if d.MaxAudioChannels == 0 || ceiling < d.MaxAudioChannels {
			d.MaxAudioChannels = ceiling
		}
	}
	// Per-profile cap on audio channels (user pref).
	if s.Channels != nil && prefs.MaxAudioChannels > 0 && *s.Channels > prefs.MaxAudioChannels {
		addReasonOnce(d, "audio_channels_exceeded")
		d.AudioDecision = "transcode"
		if d.AudioCodec == "" {
			d.AudioCodec = transcoding.DefaultAudioCodec
		}
		// Carry the cap to the builder's -ac like the client-cap branch does;
		// without it the pref only worked by accident of the stereo default.
		if d.MaxAudioChannels == 0 || prefs.MaxAudioChannels < d.MaxAudioChannels {
			d.MaxAudioChannels = prefs.MaxAudioChannels
		}
	}
}

// reasonAudioDecodedInBrowser: the selected track is decoded by the
// browser's wasm decoder, which only the segmented session feeds.
const reasonAudioDecodedInBrowser = "audio_decoded_in_browser"

// maxCopiedAudioSampleRate is the highest rate an audio track is copied at.
const maxCopiedAudioSampleRate = 48000

// Mirrors WasmAudioApplies on the spec the decision already carries.
func wasmAudioApplies(s StreamSpec, prefs TranscodingPreferences) bool {
	if !prefs.WasmAudio || !WasmAudioCodecSupported(s.Codec) {
		return false
	}
	channels := 0
	if s.Channels != nil {
		channels = *s.Channels
	}
	return WasmAudioChannelsOK(channels, prefs.MaxAudioChannels)
}

// aacMaxTargetChannels caps the transcoded AAC layout at 5.1. Multichannel
// AAC decode is universal across MSE browsers up to 6 channels (the browser
// downmixes to the output device); 7.1 AAC support is patchier, so 7.1
// sources fold to 5.1 rather than risk an undecodable rendition.
const aacMaxTargetChannels = 6

// applyAudioChannelTarget sets the transcode's channel target from the
// SELECTED source track instead of letting the builder fall back to its
// historical stereo default. Runs as a finishing pass because AudioDecision
// can flip to "transcode" in several places (codec unsupported, container,
// codec preferences). Rules:
//   - copy / mono / stereo sources: untouched (d.MaxAudioChannels stays as-is;
//     0 keeps the pre-feature hash AND the pre-feature -ac 2 bytes);
//   - multichannel source: target = min(source, client cap, profile pref cap,
//     aacMaxTargetChannels), never raising a cap already set by the
//     channels-exceeded path.
//
// A DTS/TrueHD 5.1 film therefore re-encodes to AAC 5.1 instead of being
// silently downmixed to stereo - the single biggest audible quality loss the
// transcode path had.
func applyAudioChannelTarget(d *transcoding.PlaybackDecision, specs []StreamSpec, client transcoding.ClientProfile, prefs TranscodingPreferences) {
	if d.AudioDecision != "transcode" {
		return
	}
	src := selectedAudioSpec(specs, prefs)
	if src == nil || src.Channels == nil || *src.Channels <= 2 {
		return
	}
	target := min(*src.Channels, aacMaxTargetChannels)
	if client.MaxAudioChannels > 0 {
		target = min(target, client.MaxAudioChannels)
	}
	if prefs.MaxAudioChannels > 0 {
		target = min(target, prefs.MaxAudioChannels)
	}
	if d.MaxAudioChannels > 0 {
		target = min(target, d.MaxAudioChannels)
	}
	if target > 2 {
		d.MaxAudioChannels = target
	}
}

// applySiblingAudioUndecodable keeps a file off the raw-file paths when it
// carries an audio track the client cannot decode beside the selected one. A
// direct play hands the player every track and the player picks its own: a
// phone opened an undecodable DTS track next to the AC-3 the verdict had
// judged, and failed at the first frame. The segmented session serves the
// selected track alone, so the reason only routes; the copy verdicts stay.
func applySiblingAudioUndecodable(d *transcoding.PlaybackDecision, specs []StreamSpec, client transcoding.ClientProfile, prefs TranscodingPreferences) {
	// Already segmented: the session serves the selected track alone.
	if len(d.TranscodeReasons) > 0 && !onlyContainerIssue(d.TranscodeReasons) {
		return
	}
	sel := selectedAudioSpec(specs, prefs)
	for i := range specs {
		s := &specs[i]
		if s.Type != "audio" || s == sel {
			continue
		}
		if !audioCodecSupported(client.AudioCodecs, s.Codec) {
			addReasonOnce(d, "sibling_audio_undecodable")
			return
		}
	}
}

// applyPackagedAudioPassthrough demotes a "copy" audio verdict to "transcode"
// when this session will be SEGMENTED and the selected source codec cannot ride
// a raw passthrough in our fMP4 segments for this client.
//
// Without it the decision advertised a copy the packager then silently refused:
// AudioCopyEligible dropped the track to the AAC encoder while the decision
// still said "copy" with an empty AudioCodec. Measured in prod on a 128 kbps
// MP3 DVD rip: the mobile stream panel showed "Audio [copy] - MP3
// - 128 kbps" while the segments carried AAC-LC at 195 kb/s, and `hls: ffmpeg
// start` logged `audio_codec:""` where every other session logs "aac". Nobody
// could see, from either the UI or the logs, that the track was being
// re-encoded at all.
//
// Runs BEFORE resolvePlayMethod, and returns early when nothing has demanded a
// transcode yet: with no reason on the board this is a DIRECT PLAY, the raw
// file is handed over untouched and no packaging constraint applies. Once any
// reason exists the session goes out as HLS - including direct_stream, whose
// "pure remux" still repackages through the same fMP4 copy rung - so the gate
// is real there. Adding the reason also demotes direct_stream to transcode on
// its own, because isDirectStreamEligible requires both tracks to copy.
func applyPackagedAudioPassthrough(d *transcoding.PlaybackDecision, specs []StreamSpec, client transcoding.ClientProfile, prefs TranscodingPreferences) {
	if d.AudioDecision != "copy" || len(d.TranscodeReasons) == 0 {
		return
	}
	src := selectedAudioSpec(specs, prefs)
	if src == nil || AudioCopyCodecAllowedFor(src.Codec, client) {
		return
	}
	d.AudioDecision = "transcode"
	addReasonOnce(d, "audio_passthrough_unsupported")
	if d.AudioCodec == "" {
		d.AudioCodec = transcoding.DefaultAudioCodec
	}
}

// selectedAudioSpec returns the audio stream the client will actually hear:
// the prefs.AudioTrack audio-relative index when selected (honored even for
// commentary tracks), else the default-flag track skipping commentary when a
// non-commentary audio exists, else the first audio stream.
//
// Commentary skip rule: when the implicit fallback would select a
// commentary-flagged track (either the default or the sole track), but a
// non-commentary audio track exists, the first non-commentary track is
// returned instead. If every audio track is commentary the behaviour is
// unchanged (a commentary track is better than silence).
func selectedAudioSpec(specs []StreamSpec, prefs TranscodingPreferences) *StreamSpec {
	audIdx := 0
	var def, firstNonCommentary, first *StreamSpec
	for i := range specs {
		s := &specs[i]
		if s.Type != "audio" {
			continue
		}
		if prefs.AudioTrack >= 0 && audIdx == prefs.AudioTrack {
			return s
		}
		if s.IsDefault && def == nil {
			def = s
		}
		if !s.Commentary && firstNonCommentary == nil {
			firstNonCommentary = s
		}
		if first == nil {
			first = s
		}
		audIdx++
	}
	// An explicit selection out of range names nothing: the request entry
	// points fall back to the default track for it (explicitAudioTrack), and
	// judging nothing would wave a DTS default through as a copy.
	// If the default track exists and is NOT commentary, return it unchanged.
	if def != nil && !def.Commentary {
		return def
	}
	// If the default track IS commentary but a non-commentary alternative exists,
	// prefer the non-commentary track so director/cast commentary tracks are not
	// played by default even when the container flags them as the default stream.
	if firstNonCommentary != nil {
		return firstNonCommentary
	}
	// All audio tracks are commentary (or no default): fall back to the original
	// logic (default if flagged, else first) - commentary is better than silence.
	if def != nil {
		return def
	}
	return first
}

// evaluateSubtitle decides how the subtitle stream s (subtitle-relative index
// subIdx) is delivered. Burn-in is the only destructive path - it overlays onto
// decoded frames, so it forces a video transcode (forceBurnVideoTranscode) and
// denies the copy/remux rung. Burn is gated on the SELECTED track (not on
// mere existence), so it fires ONLY when this is
// the selected track (subIdx == prefs.SubtitleBurnInTrack) and it is a bitmap
// sub. An unselected bitmap track is a no-op - not burnt, and not deliverable as
// a sidecar - so a Blu-ray rip that merely CARRIES a PGS track still gets its
// copy rung when played with no subtitle or with a text subtitle. Text subs are
// always offered as "external" (sidecar) regardless of selection: non-destructive,
// the player picks.
func evaluateSubtitle(d *transcoding.PlaybackDecision, s StreamSpec, prefs TranscodingPreferences, subIdx int) {
	selected := subIdx == prefs.SubtitleBurnInTrack
	// A picture sidecar (.sup, .idx/.sub) is served as decoded images like a
	// text sidecar is served as WebVTT: an older player that still asks to burn
	// it would otherwise have ffmpeg map an embedded stream that is not there.
	isImage := IsImageSubtitle(s.Codec) && !s.External

	switch prefs.SubtitleBurnIn {
	case "never":
		// User forbids burn entirely. Offer as sidecar; the adapter decides how to
		// deliver a bitmap sub it can't render as text. Selection-independent.
		if d.SubtitleDecision == "" {
			d.SubtitleDecision = "external"
		}
		return
	case "always":
		// User forces burn - but the ffmpeg layer only burns IMAGE subs
		// (hls_transcoder's burnIn predicate requires IsImageSubtitle); a text sub
		// cannot be overlaid, so forcing burn would needlessly transcode the video
		// AND silently drop the subtitle. Burn only a selected image sub; a text
		// sub (selected or not) is delivered as a sidecar instead.
		if selected && isImage {
			d.SubtitleDecision = "burn"
			forceBurnVideoTranscode(d)
		} else if !isImage && d.SubtitleDecision == "" {
			d.SubtitleDecision = "external"
		}
		return
	}
	// auto / default
	if selected && isImage {
		d.SubtitleDecision = "burn"
		forceBurnVideoTranscode(d)
	} else if !isImage && d.SubtitleDecision == "" {
		// Text track → sidecar-deliverable (selected or not). An unselected bitmap
		// track falls through to a no-op: not burnt, not a sidecar candidate.
		d.SubtitleDecision = "external"
	}
}

// forceBurnVideoTranscode makes a burn-in subtitle decision imply a video
// transcode: burning overlays subtitles onto the decoded frames, which is
// impossible on a `-c:v copy` (remux) stream. Without this, a copyable H.264
// title with a burn-in subtitle would route to the copy path and the subtitles
// would be SILENTLY DROPPED. Guards "burn-in ⟹ never copy" at the source.
func forceBurnVideoTranscode(d *transcoding.PlaybackDecision) {
	if d.VideoDecision == "transcode" {
		return
	}
	d.VideoDecision = "transcode"
	d.TranscodeReasons = append(d.TranscodeReasons, "subtitle_burn_in")
	if d.VideoCodec == "" {
		d.VideoCodec = transcoding.DefaultVideoCodec
	}
}

func checkBitrate(d *transcoding.PlaybackDecision, servedBitrate, effectiveMaxBitrate int64) {
	servedKbps := servedBitrate / 1000
	if effectiveMaxBitrate > 0 && servedKbps > effectiveMaxBitrate {
		d.TranscodeReasons = append(d.TranscodeReasons, "bitrate_exceeded")
		d.VideoDecision = "transcode"
		d.VideoBitrate = effectiveMaxBitrate
		if d.VideoCodec == "" {
			d.VideoCodec = transcoding.DefaultVideoCodec
		}
	}
}

// webmCodecs is the codec set WebM permits (video VP8/VP9/AV1, audio
// Vorbis/Opus). Neither prober can tell a WebM from an MKV - ffprobe names the
// shared demuxer "matroska,webm", mkvgo reports the family - but a browser's
// demuxer does not read the DocType either: a Matroska whose video and audio
// tracks all sit in this set plays as WebM wherever WebM plays.
var webmCodecs = map[string]bool{"vp8": true, "vp9": true, "av1": true, "vorbis": true, "opus": true}

func firstOrEmpty(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// webmShaped reports whether every video and audio track is a WebM codec (at
// least one such track). Subtitle tracks are not judged: a browser ignores the
// Matroska text tracks it cannot read and the sidecar route serves them.
func webmShaped(specs []StreamSpec) bool {
	judged := 0
	for _, s := range specs {
		switch s.Type {
		case "video":
			if !webmCodecs[normalizeVideoCodec(s.Codec)] {
				return false
			}
		case "audio":
			if !webmCodecs[normalizeAudioCodec(s.Codec)] {
				return false
			}
		default:
			continue
		}
		judged++
	}
	return judged > 0
}

// checkContainer judges the container against what the client declared. The
// Matroska family needs care: the probers name both MKV and WebM "matroska",
// but a browser only plays the raw file when it is served as WebM - Firefox
// refuses `video/x-matroska` outright (measured: the player looped
// on a .mkv it could not open), and the Content-Type follows the extension.
// So a "webm" client takes a Matroska only when the file IS a .webm and every
// track is a WebM codec; an "mkv" client (native players) takes any Matroska.
func checkContainer(d *transcoding.PlaybackDecision, containerFormat string, specs []StreamSpec, client transcoding.ClientProfile, sourcePath string) {
	containerLower := strings.ToLower(containerFormat)
	if containerLower == "matroska" || containerLower == "webm" {
		if contains(client.Containers, "mkv") {
			return
		}
		isWebMFile := containerLower == "webm" || strings.EqualFold(filepath.Ext(sourcePath), ".webm")
		if isWebMFile && contains(client.Containers, "webm") && webmShaped(specs) {
			return
		}
		d.TranscodeReasons = append(d.TranscodeReasons, "container_incompatible")
		return
	}
	if !contains(client.Containers, containerLower) {
		d.TranscodeReasons = append(d.TranscodeReasons, "container_incompatible")
	}
}

// applyCodecPreferences overrides VideoCodec / AudioCodec with the user's
// preferred codec when the source (the SELECTED audio track) differs AND the
// client decodes the preferred codec - a preference the client cannot play is
// ignored, never enforced. Forces a transcode when the source was copying.
func applyCodecPreferences(d *transcoding.PlaybackDecision, streams []StreamSpec, client transcoding.ClientProfile, prefs TranscodingPreferences) {
	if pref := prefs.PreferredVideoCodec; pref != "" && pref != "auto" {
		want := normalizeVideoCodec(pref)
		if videoCodecSupported(client.VideoCodecs, want) && normalizeVideoCodec(findStreamCodec(streams, "video")) != want {
			d.VideoCodec = want
			if d.VideoDecision != "transcode" {
				d.VideoDecision = "transcode"
				d.TranscodeReasons = append(d.TranscodeReasons, "preferred_video_codec")
			}
		}
	}
	if pref := prefs.PreferredAudioCodec; pref != "" && pref != "auto" {
		want := normalizeAudioCodec(pref)
		sel := selectedAudioSpec(streams, prefs)
		if sel != nil && audioCodecSupported(client.AudioCodecs, want) && normalizeAudioCodec(sel.Codec) != want {
			d.AudioCodec = want
			if d.AudioDecision != "transcode" {
				d.AudioDecision = "transcode"
				d.TranscodeReasons = append(d.TranscodeReasons, "preferred_audio_codec")
			}
		}
	}
}

// isDirectStreamEligible reports that the only thing keeping this off direct
// play is an incompatible container while both streams still copy - i.e. a pure
// remux (direct_stream), no re-encoding.
//
// "wasm" is excluded on purpose: PlayMethod routes (direct_stream hands web the
// /transcode?remux=1 pipe) and the wasm path needs the HLS master. The UI names
// the method from the per-track decisions instead (effectivePlayMethod).
func isDirectStreamEligible(d *transcoding.PlaybackDecision) bool {
	return onlyContainerIssue(d.TranscodeReasons) &&
		d.VideoDecision == "copy" && d.AudioDecision == "copy"
}

// applyNeedsRemux keeps a file stored in one-track blocks off the raw-file
// paths: the reason forces the segmented session (resolvePlayMethod reads a
// non-empty reason list as "transcode"), which only the packager serves (it
// reads the file track by track); any other plan gets the typed
// file_needs_remux shed. Both tracks keep their copy verdicts - the reason is
// about the container's layout, not the codecs.
func applyNeedsRemux(d *transcoding.PlaybackDecision, prefs TranscodingPreferences) {
	if !prefs.SourceNeedsRemux {
		return
	}
	d.TranscodeReasons = append(d.TranscodeReasons, "file_needs_remux")
}

// applyContainerDamaged keeps a file whose container a device's demuxer stops
// on off direct play: a few undecodable bytes ffmpeg and mkvgo step over end
// the playback on a television. The reason weighs like an incompatible
// container - both tracks keep their copy verdicts and the server remuxes
// them (direct_stream, the HLS copy rung) - never a re-encode.
func applyContainerDamaged(d *transcoding.PlaybackDecision, prefs TranscodingPreferences) {
	if !prefs.SourceRefusesDirectPlay {
		return
	}
	d.TranscodeReasons = append(d.TranscodeReasons, "container_damaged")
}

func resolvePlayMethod(d *transcoding.PlaybackDecision, client transcoding.ClientProfile) {
	switch {
	case len(d.TranscodeReasons) == 0:
		d.PlayMethod = "direct_play"
	case isDirectStreamEligible(d):
		d.PlayMethod = "direct_stream"
		d.Container = preferredContainer(client.Containers)
	default:
		d.PlayMethod = "transcode"
		if d.Container == "" {
			d.Container = preferredContainer(client.Containers)
		}
	}
}

// Fallback audio bitrate (kbps) when a transcode decision carries no explicit
// target. The VIDEO bitrate stays 0 = "follows the source" (the ladder is
// raised to the source bitrate); a placeholder here reached the stream panel
// as "4.0 Mbps" on a 70 Mb/s rung.
const defaultAudioBitrateKbps = 192

func applyDefaultBitrates(d *transcoding.PlaybackDecision) {
	if d.AudioDecision == "transcode" && d.AudioBitrate == 0 {
		d.AudioBitrate = defaultAudioBitrateKbps
	}
}

func findStreamCodec(streams []StreamSpec, streamType string) string {
	for _, s := range streams {
		if s.Type == streamType {
			return strings.ToLower(s.Codec)
		}
	}
	return ""
}

func contains(list []string, val string) bool {
	for _, v := range list {
		if strings.EqualFold(v, val) {
			return true
		}
	}
	return false
}

// normalizeVideoCodec folds the common aliases of a video codec to one canonical
// name (the ffprobe spelling the prober stores) via the single canonical table
// in transcoding.CanonicalVideoCodec. A client that advertises "h265" or "hvc1"
// means HEVC; without this fold it would not match a source probed as "hevc"
// and the stream would be needlessly transcoded. Unrecognised codecs fall back
// to lowercase passthrough so two-sided comparisons still degrade to a plain
// string match instead of colliding on "".
func normalizeVideoCodec(c string) string {
	if canon := transcoding.CanonicalVideoCodec(c); canon != "" {
		return canon
	}
	return strings.ToLower(c)
}

// videoCodecSupported reports whether the client can play srcCodec, comparing on
// the canonical codec name so codec aliases (h265==hevc) match.
func videoCodecSupported(clientCodecs []string, srcCodec string) bool {
	want := normalizeVideoCodec(srcCodec)
	for _, c := range clientCodecs {
		if normalizeVideoCodec(c) == want {
			return true
		}
	}
	return false
}

// normalizeAudioCodec folds the common spellings of an audio codec to one
// canonical name (the ffprobe spelling the prober stores). A client that
// advertises the hyphenated RFC/MIME forms ("ac-3", "e-ac-3", "ec-3") or "mp4a"
// means the same codec the prober probed as "ac3"/"eac3"/"aac"; without this fold
// it would not match and the audio would be needlessly transcoded.
func normalizeAudioCodec(c string) string {
	switch strings.ToLower(c) {
	case "ac3", "ac-3":
		return "ac3"
	case "eac3", "e-ac-3", "ec-3", "ec3":
		return "eac3"
	case "aac", "mp4a", "aac_latm":
		return "aac"
	case "mp3", "mp3float":
		return "mp3"
	case "dts", "dca", "dts-hd", "dtshd", "dts_hd":
		return "dts"
	case "truehd", "mlp":
		return "truehd"
	}
	// Every PCM sample layout the prober names (pcm_s16le, pcm_s24le,
	// pcm_bluray...) is the one codec a client declares as "pcm".
	if l := strings.ToLower(c); strings.HasPrefix(l, "pcm_") || l == "lpcm" {
		return "pcm"
	}
	return strings.ToLower(c)
}

// audioCodecSupported reports whether the client can play srcCodec, comparing on
// the canonical codec name so codec aliases (ac-3==ac3, e-ac-3==eac3) match.
func audioCodecSupported(clientCodecs []string, srcCodec string) bool {
	want := normalizeAudioCodec(srcCodec)
	for _, c := range clientCodecs {
		if normalizeAudioCodec(c) == want {
			return true
		}
	}
	return false
}

func containsReason(reasons []string, reason string) bool {
	return slices.Contains(reasons, reason)
}

func onlyContainerIssue(reasons []string) bool {
	for _, r := range reasons {
		if r != "container_incompatible" && r != "container_damaged" {
			return false
		}
	}
	return len(reasons) > 0
}

func preferredContainer(containers []string) string {
	if len(containers) > 0 {
		return containers[0]
	}
	return "mp4"
}

// normalizedCodecList lowercases and trims a client codec list, dropping blanks.
func normalizedCodecList(in []string) []string {
	var out []string
	for _, c := range in {
		if c = strings.ToLower(strings.TrimSpace(c)); c != "" {
			out = append(out, c)
		}
	}
	return out
}
