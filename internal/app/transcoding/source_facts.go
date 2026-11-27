package transcoding

// source_facts.go - pure helpers that read facts off the source MediaStream
// slice (codec, HDR, SAR, ten-bit...) and off the served-audio decision.
// Moved from the http adapter (transcode_vod_source_helpers.go) as part of
// the PlaybackPlanResolver migration: the plan resolution consumes them here,
// and the adapter keeps thin aliases for its remaining call sites.

import (
	"strings"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/eveyproject/evey/internal/pkg/hdr"
)

// SourceCopyVideoRange maps the source's HDR type to the HLS VIDEO-RANGE
// attribute the copy rung must advertise ("PQ"/"HLG"), or "" for SDR. Uses
// the same hdr.DetectHDR as the decision, so the attribute can't contradict
// the copy-vs-tonemap routing. Dolby Vision never reaches here as raw PQ
// unless its base layer is compatible (DetectHDR reports the base type).
func SourceCopyVideoRange(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		info := hdr.DetectHDR([]hdr.VideoStream{s})
		if !info.IsHDR {
			return ""
		}
		switch info.Type {
		case "hlg":
			return "HLG"
		case "hdr10", "hdr10+":
			return "PQ"
		}
		if DoViBaseLayerServable(s.Codec, s.DoViProfile, s.DoViBLCompat) {
			return "PQ" // the packager serves the HDR10 base layer alone
		}
		return "" // other dolby_vision etc. - never served as copy, no attribute
	}
	return ""
}

// SourceCopyVideoCodec returns the RFC-6381 codec string (avc1.PPCCLL /
// hvc1.P.C.Lxxx.B0) to advertise for a copy rung of the source video stream,
// or "" when the source is not copy-eligible (the eligibility gates - level,
// HDR ground truth, DoVi policy - live in CopyVideoCodecString). The manifest
// only uses it for a rung whose HLSProfile.Copy is true.
// SourceTranscodeVideoRange is the HDR range the TRANSCODE pipeline sees:
// "PQ" for HDR10/HDR10+ and for a Dolby Vision base layer (profile 7/8 are
// PQ underneath), "HLG", "" for SDR and for profile 5 whose IPTPQc2 base
// layer no PQ-only tone-mapper or Main10 passthrough can carry.
func SourceTranscodeVideoRange(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		info := hdr.DetectHDR([]hdr.VideoStream{s})
		if !info.IsHDR {
			return ""
		}
		switch info.Type {
		case "hlg":
			return "HLG"
		case "hdr10", "hdr10+":
			return "PQ"
		case "dolby_vision":
			if info.DoViProfile == 5 {
				return ""
			}
			return "PQ"
		}
		return ""
	}
	return ""
}

// PackagerCopyVideoCodec is SourceCopyVideoCodec for a copy the packager
// carries: it also serves the base layer of a Dolby Vision profile 7 track
// (DoViBaseLayerServable), which the ffmpeg copy rung cannot separate from
// its enhancement layer. The string is the base layer's own.
func PackagerCopyVideoCodec(streams []*library.MediaStream) string {
	if c := SourceCopyVideoCodec(streams); c != "" {
		return c
	}
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		if len(s.Keyframes) == 0 || !DoViBaseLayerServable(s.Codec, s.DoViProfile, s.DoViBLCompat) {
			return ""
		}
		src := copySourceOf(s)
		src.DoViProfile, src.DoViBLCompat = nil, nil
		return CopyVideoCodecString(src)
	}
	return ""
}

// SourceDoViBaseLayerServable reports a source whose video is a Dolby Vision
// track the packager serves as its base layer alone (DoViBaseLayerServable).
func SourceDoViBaseLayerServable(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		return DoViBaseLayerServable(s.Codec, s.DoViProfile, s.DoViBLCompat)
	}
	return false
}

// PackagerVideoCopyEligible is VideoCopyEligible for the packager.
func PackagerVideoCopyEligible(decision transcoding.PlaybackDecision, streams []*library.MediaStream) bool {
	return decision.VideoDecision == "copy" && PackagerCopyVideoCodec(streams) != ""
}

func SourceCopyVideoCodec(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		// No copy rung without the keyframe index: the copy plan (segment cuts +
		// StartSec) is built from s.Keyframes, so an item that has not been
		// keyframe-backfilled yet must fall back to transcode rather than route to
		// copy and break on an empty plan. Critical now that the rung is on by
		// default - the worker backfills keyframes_ms only after level.
		if len(s.Keyframes) == 0 {
			return ""
		}
		return CopyVideoCodecString(CopySource{
			Codec:         s.Codec,
			Profile:       s.Profile,
			CodecString:   derefStr(s.CodecString),
			Level:         s.Level,
			TenBit:        StreamIsTenBit(s),
			ColorTransfer: s.ColorTransfer,
			DoViProfile:   s.DoViProfile,
			DoViBLCompat:  s.DoViBLCompat,
			FrameRateMode: s.FrameRateMode,
			Width:         derefInt(s.Width),
			Height:        derefInt(s.Height),
		})
	}
	return ""
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// SourceCopyBlocker names why the source video cannot ride the copy rung
// ("" when it can): "no_video", "no_keyframes", or a CopyBlocker gate.
func SourceCopyBlocker(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		if len(s.Keyframes) == 0 {
			return "no_keyframes"
		}
		return CopyBlocker(copySourceOf(s))
	}
	return "no_video"
}

// SourceIndexOnlyBlocksCopy reports whether the keyframe index is the ONLY
// thing keeping the source video off the copy rung: it has none yet, and
// every other gate (codec, profile, level, bit depth, HDR/DoVi, frame-rate
// mode) passes. Building the index is then worth the read; for a source
// blocked for another reason it would change nothing.
func SourceIndexOnlyBlocksCopy(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		return len(s.Keyframes) == 0 && CopyBlocker(copySourceOf(s)) == ""
	}
	return false
}

func copySourceOf(s *library.MediaStream) CopySource {
	return CopySource{
		Codec:         s.Codec,
		Profile:       s.Profile,
		CodecString:   derefStr(s.CodecString),
		Level:         s.Level,
		TenBit:        StreamIsTenBit(s),
		ColorTransfer: s.ColorTransfer,
		DoViProfile:   s.DoViProfile,
		DoViBLCompat:  s.DoViBLCompat,
		FrameRateMode: s.FrameRateMode,
		Width:         derefInt(s.Width),
		Height:        derefInt(s.Height),
	}
}

// TranscodeCause labels why a session encodes video instead of copying it: the
// first client-side reason when the decision transcodes, else the source-side
// copy blocker ("copy_blocked:<gate>"), else "copy_rung_unavailable" (producer
// off, disk guard). The closed label set of the transcode-sessions metric.
func TranscodeCause(decision transcoding.PlaybackDecision, streams []*library.MediaStream) string {
	if decision.VideoDecision == "transcode" {
		pinned := false
		for _, r := range decision.TranscodeReasons {
			switch {
			case r == "container_incompatible", r == "container_damaged":
			case strings.HasPrefix(r, "audio_"):
				// An audio reason says nothing about why the picture is encoded.
			case r == "decision_pinned":
				// The pin held a copy verdict to transcode: the cause is the
				// rung the copy could not get, read below from the source.
				pinned = true
			default:
				return r
			}
		}
		if !pinned {
			return "video_transcode"
		}
	}
	if b := SourceCopyBlocker(streams); b != "" {
		return "copy_blocked:" + b
	}
	return "copy_rung_unavailable"
}

// VideoCopyEligible reports whether the SOURCE itself can ride a copy rung:
// the decision says copy and the video codec is one we can carry verbatim.
// This is the only part the mkvgo packager shares with the ffmpeg copy rung -
// everything else (a wired copy producer, the disk guard) is about ffmpeg
// WRITING segments, which the packager never does.
func VideoCopyEligible(decision transcoding.PlaybackDecision, streams []*library.MediaStream) bool {
	return decision.VideoDecision == "copy" && SourceCopyVideoCodec(streams) != ""
}

// audioCopyCodecs are the source codecs the muxed pipeline may pass through
// (`-c:a copy`) for EVERY client. The DECISION already guarantees the client
// decodes the selected track (evaluateAudio checks client.AudioCodecs, which
// the web player fills from canPlayType - ac-3/ec-3 only appear on Safari/
// TV-class clients); this set additionally bounds passthrough to codecs whose
// fMP4 muxing and RFC 6381 CODECS attribute (mp4a.40.2 / ac-3 / ec-3) are
// wired everywhere.
var audioCopyCodecs = map[string]bool{"aac": true, "ac3": true, "eac3": true}

// fmp4PassthroughOptIn bounds what a client may ADD to the set above by
// declaring FMP4AudioPassthrough. mp3 muxes into fMP4 as an `mp4a` sample entry
// and advertises as mp4a.40.34 - verified on prod bytes (2026-09-06): the
// packaging evey uses (`-c:a copy -f hls -hls_segment_type fmp4`) produces an
// init + segments that read back as `mp3, mp4a, 48000, 2`. media3/ExoPlayer
// plays that; AVPlayer does not take MP3 in fMP4 at all, and the web declares
// mp3 unconditionally, so this stays OPT-IN rather than a blanket widening.
//
// Why it matters: re-encoding an already-lossy source cascades. Measured on a
// 128 kbps MP3 DVD rip (2026-09-06), coding noise under the signal at the
// 192k AAC rendition: 30.6 dB on dialogue, 20.3 dB on dense music - BELOW the
// 26.9 dB the 128k rendition scored on a clean source in September, which is
// what "the background is not on the same plane as the voices" sounds like.
// A passthrough adds exactly none of it.
//
// opus (2026-09-29): every Blender open movie the demo ships carries Opus,
// and the HLS session re-encoded it to AAC for nothing - MSE takes Opus in
// fMP4 on Chrome and Firefox (isTypeSupported audio/mp4;codecs="opus"), not on
// Safari, hence opt-in like mp3. The muxed bytes read back as `opus, Opus,
// 48000, 2` (ffmpeg 7 `-c:a copy` into fragmented MP4, measured on Sprite
// Fright), and the master advertises CODECS "opus" (audioCodecAttr).
var fmp4PassthroughOptIn = map[string]bool{"mp3": true, "opus": true}

// AudioCopyCodecAllowed reports whether a (lowercased) source audio codec is in
// the always-wired passthrough set above.
func AudioCopyCodecAllowed(codec string) bool {
	return audioCopyCodecs[codec]
}

// packagerOptInCodecs bounds what a client's FMP4AudioPassthrough declaration
// unlocks on the mkvgo packager, codec by codec, each one after its init and
// its codecs string were read on real bytes. The packager writes its own
// sample entries, so ffmpeg's opt-in set (fmp4PassthroughOptIn) says nothing
// about them.
//
// opus: the packager writes an `Opus` entry with a dOps box and names it
// "opus", the string the client probed.
var packagerOptInCodecs = map[string]bool{"opus": true}

// PackagerAudioCodecAllowedFor reports whether the packager may carry a track
// of this codec verbatim for this client: the always-wired set, plus the
// codecs of packagerOptInCodecs the client declared it takes in fMP4.
func PackagerAudioCodecAllowedFor(codec string, client transcoding.ClientProfile) bool {
	codec = normalizeAudioCodec(codec)
	if audioCopyCodecs[codec] {
		return true
	}
	if !packagerOptInCodecs[codec] {
		return false
	}
	for _, c := range client.FMP4AudioPassthrough {
		if normalizeAudioCodec(c) == codec {
			return true
		}
	}
	return false
}

// AudioCopyCodecAllowedFor is AudioCopyCodecAllowed plus whatever THIS client
// declared it accepts muxed in fMP4. A codec outside fmp4PassthroughOptIn can
// never be unlocked by a client, so a stale or hostile declaration can only
// ever select something the muxer and the manifest already know how to emit.
func AudioCopyCodecAllowedFor(codec string, client transcoding.ClientProfile) bool {
	codec = normalizeAudioCodec(codec)
	if audioCopyCodecs[codec] {
		return true
	}
	if !fmp4PassthroughOptIn[codec] {
		return false
	}
	for _, c := range client.FMP4AudioPassthrough {
		if normalizeAudioCodec(c) == codec {
			return true
		}
	}
	return false
}

// AudioCopyEligible reports whether this request's audio is served as a
// passthrough. Gates on top of the decision's copy verdict:
//   - loudnorm requires a re-encode;
//   - single-rung ladders only (the multi-variant builder always re-encodes,
//     and one hash must yield one byte stream);
//   - the source codec must be carriable for THIS client (see
//     AudioCopyCodecAllowedFor).
//
// MUST stay the single source of truth for both the fingerprint (bytes) and
// the manifest (CODECS attribute): if they disagree, the master advertises a
// codec the segments don't carry and Safari refuses to play.
func AudioCopyEligible(decision transcoding.PlaybackDecision, normalize bool, profileCount int, srcCodec string, client transcoding.ClientProfile) bool {
	return decision.AudioDecision == "copy" &&
		!normalize &&
		profileCount == 1 &&
		AudioCopyCodecAllowedFor(srcCodec, client)
}

// ServedAudioCodec is the audio codec the segments will actually carry:
// the SOURCE codec on passthrough, the decision's encoder otherwise
// ("" → AAC, the historical default).
func ServedAudioCodec(copyEligible bool, srcCodec string, decision transcoding.PlaybackDecision) string {
	if copyEligible {
		return srcCodec
	}
	return decision.AudioCodec
}

// SourceAudioCodec returns the codec of the audio-relative track audioIdx
// (the Nth audio stream, ffmpeg's 0:a:N), lowercased, or "" when absent.
func SourceAudioCodec(streams []*library.MediaStream, audioIdx int) string {
	n := 0
	for _, s := range streams {
		if s == nil || s.StreamType != "audio" {
			continue
		}
		if n == audioIdx {
			return strings.ToLower(s.Codec)
		}
		n++
	}
	return ""
}

// SourceAudioProfile returns the profile of the audio-relative track
// audioIdx, "" when absent or unprobed.
func SourceAudioProfile(streams []*library.MediaStream, audioIdx int) string {
	n := 0
	for _, s := range streams {
		if s == nil || s.StreamType != "audio" {
			continue
		}
		if n == audioIdx {
			return s.Profile
		}
		n++
	}
	return ""
}

// AACCopyDeclarable reports whether a copied track can be declared as what it
// is: always, but for AAC, whose codecs value is its audio object type - an
// AAC of unknown profile is re-encoded to AAC-LC rather than declared an AOT
// nobody read (see AACObjectType).
func AACCopyDeclarable(codec, profile string) bool {
	if normalizeAudioCodec(codec) != "aac" {
		return true
	}
	_, ok := AACObjectType(profile)
	return ok
}

// SourceSubtitleCodec returns the codec of the burn-in subtitle track (the Nth
// subtitle stream, ffmpeg's 0:s:N), lowercased, or "" when absent. The VOD
// pipeline re-derives burn-in eligibility inside the ffmpeg builder from this
// codec (IsImageSubtitle), so it MUST be threaded or a bitmap subtitle the
// decision forced a transcode to burn is silently dropped.
func SourceSubtitleCodec(streams []*library.MediaStream, subIdx int) string {
	if subIdx < 0 {
		return ""
	}
	n := 0
	for _, s := range streams {
		if s == nil || s.StreamType != "subtitle" {
			continue
		}
		if n == subIdx {
			return strings.ToLower(s.Codec)
		}
		n++
	}
	return ""
}

// SourceDeinterlaceAll reports whether the first video stream's idet content
// verdict says interlaced (the backfill's idet_interlaced = true). Drives the
// builder's deint=all fallback for sources whose container flags lie. nil
// verdict (not yet analyzed, or modern codec) ⇒ false ⇒ the unchanged
// flag-gated deinterlace.
func SourceDeinterlaceAll(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		return s.IdetInterlaced != nil && *s.IdetInterlaced
	}
	return false
}

// SourceInterlaced: the source is KNOWN interlaced - the prober's verdict
// (library.ScanType, either vocabulary) or the idet content detection saw
// combing. The verdict that lets a session-level GPU deinterlacer (QSV) run:
// unlike bwdif / yadif_cuda / deinterlace_vaapi=auto it has no per-frame flag
// gate, so it must never be applied blind to a progressive film.
func SourceInterlaced(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		if s.IdetInterlaced != nil && *s.IdetInterlaced {
			return true
		}
		return s.ScanType() == library.ScanInterlaced
	}
	return false
}

// SourceSAR returns the first video stream's sample aspect ratio ("64:45" for
// anamorphic DVD), or "" for square pixels / unprobed. Drives the builder's
// anamorphic scale correction.
// SourceTelecine: the idet backfill saw 3:2 pulldown; the software builder
// runs inverse telecine and the GPU route (no VAAPI IVTC) is skipped.
func SourceTelecine(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		return s.IdetTelecine != nil && *s.IdetTelecine
	}
	return false
}

func SourceSAR(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		if s.SampleAspectRatio != nil {
			return *s.SampleAspectRatio
		}
		return ""
	}
	return ""
}

// SourceIsHDR reports whether the first video stream is HDR, via the same
// hdr.DetectHDR the decision and the tonemap filter use.
func SourceIsHDR(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		return hdr.DetectHDR([]hdr.VideoStream{s}).IsHDR
	}
	return false
}

// SourceVideoCodec returns the first video stream's codec (empty if none), the
// codec the pipeline must DECODE. Used to gate HW on decode capability.
func SourceVideoCodec(streams []*library.MediaStream) string {
	for _, s := range streams {
		if s != nil && s.StreamType == library.StreamTypeVideo {
			return s.Codec
		}
	}
	return ""
}

// SourceVideoHeight returns the first video stream's height (0 when unprobed),
// the other half of what the pipeline must DECODE. Admission prices the pair.
// SourceVideoBitrateKbps is the probed bitrate of the first real video stream,
// 0 when unknown (the caller then falls back to the file bitrate).
func SourceVideoBitrateKbps(streams []*library.MediaStream) int64 {
	hasReal := library.HasRealVideoStream(streams)
	for _, s := range streams {
		if s == nil || s.StreamType != library.StreamTypeVideo || library.IsCoverArtStream(s, hasReal) {
			continue
		}
		if s.Bitrate != nil && *s.Bitrate > 0 {
			return *s.Bitrate / 1000
		}
		return 0
	}
	return 0
}

// SourceGrid is the segmentation grid the presentation is cut on: frame-exact
// for a constant, canonical frame rate, the legacy 3 s clock for a variable
// or unknown one (a frame count only means a length when frames are evenly
// spaced). A telecined source is cut on the rate the encoder receives:
// inverse telecine (decimate) drops one frame in five, so 90 source frames at
// 29.97 are 72 encoded ones - counted at the source rate, a 90-frame segment
// lasted 3.754 s against the 3.003 s every manifest declared (measured,
// ffmpeg 7.1). The grid's seconds are the same either way, so the audio
// renditions cut on it stay aligned.
func SourceGrid(streams []*library.MediaStream) transcoding.SegmentGrid {
	for _, s := range streams {
		if s == nil || s.StreamType != "video" {
			continue
		}
		if s.FrameRateMode == "vfr" {
			return transcoding.SegmentGrid{}
		}
		break
	}
	fps := SourceFrameRate(streams)
	if SourceTelecine(streams) {
		fps = fps * 4 / 5
	}
	return transcoding.GridForFrameRate(fps)
}

// EncodeFrameRate is the frame rate a transcode of the source is encoded at:
// the grid's when exact, else the probed rate ffmpeg's CFR output keeps
// (four fifths of it through inverse telecine); 0 when unknown.
func EncodeFrameRate(streams []*library.MediaStream) float64 {
	if g := SourceGrid(streams); g.Exact() {
		return g.FPS()
	}
	fps := SourceFrameRate(streams)
	if SourceTelecine(streams) {
		fps = fps * 4 / 5
	}
	return fps
}

// SourceFrameRate is the probed frame rate of the first video stream (0 = unknown).
func SourceFrameRate(streams []*library.MediaStream) float64 {
	for _, s := range streams {
		if s != nil && s.StreamType == library.StreamTypeVideo {
			if s.Framerate != nil && *s.Framerate > 0 {
				return *s.Framerate
			}
			return 0
		}
	}
	return 0
}

func SourceVideoHeight(streams []*library.MediaStream) int {
	for _, s := range streams {
		if s != nil && s.StreamType == library.StreamTypeVideo {
			if s.Height != nil && *s.Height > 0 {
				return *s.Height
			}
			return 0
		}
	}
	return 0
}

// SourceVideoTenBit reports whether the source's video stream is ≥10-bit
// (HEVC Main10 / yuv420p10le). Used to gate the HW path off when the calibrated
// backend's VPP can't fold 10-bit down to 8-bit (see EncodeCapability.HW10BitTranscode).
func SourceVideoTenBit(streams []*library.MediaStream) bool {
	for _, s := range streams {
		if s != nil && s.StreamType == library.StreamTypeVideo {
			return StreamIsTenBit(s)
		}
	}
	return false
}

// StreamIsTenBit detects ≥10-bit video from the probed bit depth or, since
// ffprobe leaves bits_per_raw_sample empty for many HEVC rips, the codec
// profile name ("Main 10", "High 10").
func StreamIsTenBit(s *library.MediaStream) bool {
	if s == nil {
		return false
	}
	if s.BitDepth != nil && *s.BitDepth >= 10 {
		return true
	}
	// Lower-cased to match hdr.DetectHDR's profile predicate (e.g. "Main 10",
	// "High 10") - the two ten-bit rules must agree across layers.
	return strings.Contains(strings.ToLower(s.Profile), "10")
}

// SourceDimsOf extracts the first video stream's resolution + 10-bit flag.
// Streams may be missing (degenerate file) - zero Width/Height is handled by
// CapLadderToSource as "unknown, don't cap". Width/Height are *int on the
// domain type so a missing probe doesn't conflate "unknown" with "zero pixels".
func SourceDimsOf(streams []*library.MediaStream) SourceDims {
	var dims SourceDims
	for _, s := range streams {
		if s != nil && s.StreamType == "video" {
			if s.Width != nil {
				dims.Width = *s.Width
			}
			if s.Height != nil {
				dims.Height = *s.Height
			}
			dims.Codec = s.Codec
			dims.TenBit = StreamIsTenBit(s)
			if s.PixelFormat != nil {
				dims.PixelFormat = *s.PixelFormat
			}
			dims.HDRRange = SourceTranscodeVideoRange(streams)
			dims.Telecine = SourceTelecine(streams)
			dims.Interlaced = SourceInterlaced(streams)
			break
		}
	}
	return dims
}

// SourceAudioChannels is the channel count of the audioIdx-th AUDIO stream, or
// 0 when the stream does not exist or was never probed. Audio-relative index,
// like SourceAudioCodec.
//
// 0 means UNKNOWN and callers must treat it as such: the wasm-audio gate reads
// this to refuse handing a Dolby track the client has to decode itself when it
// carries more channels than a constrained device sustains (an E-AC-3 7.1 track
// silenced a Chromecast and got the receiver killed, prod 2026-07-30), and
// guessing "probably stereo" here would re-open exactly that door.
func SourceAudioChannels(streams []*library.MediaStream, audioIdx int) int {
	n := 0
	for _, s := range streams {
		if s == nil || s.StreamType != "audio" {
			continue
		}
		if n == audioIdx {
			if s.Channels == nil || *s.Channels < 0 {
				return 0
			}
			return *s.Channels
		}
		n++
	}
	return 0
}

// SourceSnapshot is every fact about the source a resolution reads, taken
// ONCE at the start of Resolve with the helpers above and carried by the
// request (PlaybackRequest.Source), so the ladder, the route, the fingerprint
// and the producer pick read the same facts instead of each walking the
// stream slice again (ADR-0030). The track-scoped facts are those of the
// request's selected audio and burn-in subtitle tracks.
type SourceSnapshot struct {
	SourceDims
	// CopyVideoCodec is the codec a raw copy rung would carry, "" when the
	// source is not copy-eligible (SourceCopyVideoCodec).
	CopyVideoCodec string
	IsHDR          bool
	DeinterlaceAll bool
	SAR            string
	FPS            float64
	// BitrateKbps is the request's SourceBitrateKbps (the file's when the
	// stream's is unknown); 0 = unknown.
	BitrateKbps int64
	// PeakKbps is what a copy pushes down the line (the file bitrate, every
	// track): the figure a client's measured line is judged against.
	PeakKbps int64
	// AudioCodec / AudioChannels are the selected audio track's (request
	// AudioTrack, audio-relative); "" / 0 when absent or unprobed.
	AudioCodec    string
	AudioChannels int
	// AudioProfile is the selected track's profile ("LC", "HE-AAC"...).
	AudioProfile string
	// SubtitleCodec is the burn-in track's codec, "" when none is selected.
	SubtitleCodec string
	taken         bool
}

// SnapshotOf reads the snapshot off a request. Pure: the same request always
// yields the same snapshot (the golden files lock every field's derivation).
func SnapshotOf(req PlaybackRequest) SourceSnapshot {
	s := req.Streams
	return SourceSnapshot{
		SourceDims:     SourceDimsOf(s),
		CopyVideoCodec: SourceCopyVideoCodec(s),
		IsHDR:          SourceIsHDR(s),
		DeinterlaceAll: SourceDeinterlaceAll(s),
		SAR:            SourceSAR(s),
		FPS:            SourceFrameRate(s),
		BitrateKbps:    req.SourceBitrateKbps,
		PeakKbps:       req.SourcePeakKbps,
		AudioCodec:     SourceAudioCodec(s, req.AudioTrack),
		AudioChannels:  SourceAudioChannels(s, req.AudioTrack),
		AudioProfile:   SourceAudioProfile(s, req.AudioTrack),
		SubtitleCodec:  SourceSubtitleCodec(s, req.SubtitleBurnInTrack),
		taken:          true,
	}
}

// Taken reports whether the snapshot was read (a zero PlaybackRequest.Source
// means the caller skipped Resolve; the resolver then takes it itself).
func (s SourceSnapshot) Taken() bool { return s.taken }

// Facts projects the snapshot onto the ladder engine's input.
func (s SourceSnapshot) Facts() transcoding.SourceFacts {
	f := transcoding.SourceFacts{
		Width: s.Width, Height: s.Height, Codec: s.Codec, TenBit: s.TenBit,
		HDRRange: s.HDRRange, Telecine: s.Telecine, BitrateKbps: s.BitrateKbps,
		FPS: s.FPS,
	}
	if num, den, ok := parseSARRatio(s.SAR); ok && num != den {
		f.SARNum, f.SARDen = num, den
	}
	return f
}

// Class names the DECODE workload admission prices.
func (s SourceSnapshot) Class() transcoding.SourceClass {
	return transcoding.SourceClass{Codec: s.Codec, Height: s.Height}
}
