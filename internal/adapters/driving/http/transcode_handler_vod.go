package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	domainplayback "github.com/eveyproject/evey/internal/domain/playback"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	appmedia "github.com/eveyproject/evey/internal/app/media"
	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	pkgcache "github.com/eveyproject/evey/internal/pkg/cache"
	"github.com/eveyproject/evey/internal/pkg/metrics"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type hlsVODServe struct {
	libSvc        MediaStreamsGetter
	libraryAccess LibraryAccessChecker
	parental      ParentalChecker
	// streamTokens mints the next episode's cast token in serveCastNext.
	// nil = cast-next answers 503 (fail closed).
	streamTokens *appmedia.StreamTokenStore
	profilePrefs ProfilePrefsGetter
	// probeSignals records a cost-modelled rung shipping at its advertised
	// ceiling, for the background P3 probe worker. Nil-safe; never runs a probe.
	probeSignals         *apptranscoding.ProbeSignalStore
	audioNormalizeGetter func(ctx context.Context) bool
	// audioEncoderIDGetter: see ServerConfig.AudioEncoderIDGetter.
	audioEncoderIDGetter func() string
	userMaxStreams       UserMaxStreamsGetter
	// subtitlePrewarm fills the subtitle cache in the background from playback
	// start, so the subtitle menu is not the thing that pays for a full read of
	// the container. nil = disabled. See subtitle_prewarm.go.
	subtitlePrewarm *subtitlePrewarmer
	startHints      positionHints[float64] // master's ?startSec= (seconds) -> variant pre-warm
	livePositions   positionHints[int]     // decision hash -> last segment served, for a later init
	firstSegment    firstSegmentClock      // master -> first media segment, evey_hls_first_segment_seconds

	// frameRateProbe + encoderReorderProbe: wired when the host can measure a
	// transcoded video's timing; they gate the transcoded ladder's renditions.
	frameRateProbe      func(ctx context.Context, path string) float64
	encoderReorderProbe func(ctx context.Context, codec, accel, device string, features []string) (int, bool)

	manifestGen *apptranscoding.ManifestGenerator
	cache       *apptranscoding.SegmentCache

	// selector routes each request to the software or hardware StreamProducer.
	// The software producer is the long-lived, input-paced, single-rendition
	// paced single-encoder model (sane on a weak NAS with hw_accel off); the hardware
	// producer is the multi-session burst-ahead orchestrator (a GPU
	// parallelises rungs cheaply). The resolved plan's route picks the side
	// (ProducerForPlan), so the manifest, the fingerprint and the routing
	// never disagree on which path a request takes. Nil in hand-built test
	// handlers, which then fall back to the orchestrator field below.
	selector *apptranscoding.ProducerSelector

	// orchestrator is the hardware StreamProducer (the multi-session rafale
	// machine). Production wires it INSIDE the selector; this field is the
	// no-selector fallback so tests that construct the handler by hand keep a
	// working producer. When the selector is set it takes precedence.
	orchestrator *apptranscoding.SegmentOrchestrator

	// copyProducer serves the H.264 video-COPY (remux) rung when wired: a
	// dedicated SoftwareProducer in copy mode - the paced remux, one
	// `-c:v copy` + AAC session, seek = restart. nil = no copy path, every
	// request routes through the selector (transcode). Wired whatever the
	// admin switch says: remuxCopyFlag decides per playback whether a new
	// master may use it. Interface-typed because both producers satisfy it;
	// only copy requests (isCopyRequest) are routed here.
	copyProducer apptranscoding.StreamProducer
	// remuxCopyFlag / packagerFlag are the admin switches over the two
	// packaging engines (transcoding.remux_copy, transcoding.hls_ondemand),
	// read where a playback starts and carried by its URLs from there
	// (transcode_serving_gates.go). nil = open: the wiring alone decides.
	remuxCopyFlag *liveServerFlag
	packagerFlag  *liveServerFlag
	// keyframeWarmer nudges the bounded on-demand index walk. Optional (nil =
	// no nudge); see copyBlockedOnlyByMissingIndex for why it matters here.
	keyframeWarmer func(ctx context.Context, mediaID, path string) bool
	// videoAdmission is the limiter's read-only probe, used to shed a variant
	// playlist before a player commits to a stream. Optional (nil = no early
	// shed; the segment route still gates authoritatively). Takes the resolved
	// fingerprint so the probe prices the very route the spawn will charge.
	videoAdmission func(key string, fp apptranscoding.DecisionFingerprint, topHeight int) bool
	// videoFitsIdle tells a host that is busy from one that can never encode
	// this stream: false = over the whole calibrated budget even with nothing
	// else playing. Optional (nil = every refusal stays the retryable shed).
	videoFitsIdle func(fp apptranscoding.DecisionFingerprint, topHeight int) bool
	// calibrating reports a calibration benchmark in flight: its encodes pin
	// the host, so a NEW encoded stream would stall and pollute the measure.
	// Such a request is shed with ErrCodeCalibrating (a ~2 min Retry-After)
	// instead of "too many streams". Optional (nil = never calibrating).
	calibrating func() bool
	// admissionRoute asks the admission shaper for this stream's pinned route
	// and ladder ceiling (see the plan's ladder shaping, its third cap): a hw stream on
	// a full GPU pool spills to the software route when the CPU pool has room.
	// Optional: nil keeps the natural shape and viewers over budget are shed.
	admissionRoute func(key string, req apptranscoding.RouteAdmission) apptranscoding.RouteGrant
	// admissionPinnedClass reads the class a live pin was granted under, so
	// the fingerprint's hw fields and the spawn's producer follow the pinned
	// route rather than the natural one. Optional.
	admissionPinnedClass func(key string) (apptranscoding.LadderClass, bool)
	// admissionBind reports the fingerprint hash built under a pin so the
	// shaper can freeze the ceiling while that session holds a slot. Optional.
	admissionBind func(key, fingerprintHash string)

	// streamHashes remembers which decision hash each PLAYBACK STREAM (one
	// player instance, keyed by its stream token) currently sits on, so a
	// track/subtitle/offset switch - which re-fingerprints the SAME viewing
	// session - can be told apart from a genuine second viewer. Optional: nil
	// disables the reclaim below entirely (prior behaviour).
	streamHashes *apptranscoding.StreamHashRegistry
	// ownLeftoverMinIdle is reclaimOwnLeftovers' idle floor (tests lower it).
	ownLeftoverMinIdle time.Duration
	// reclaimHash kills the encoders of a hash no stream is on anymore and
	// returns how many died. Paired with streamHashes: without it the registry
	// would observe supersessions and do nothing. Optional.
	reclaimHash func(hash, reason string) int
	// admissionFrozenLadder / admissionFreezeLadder read-verbatim the shaped ABR
	// ladder EMITTED ONCE for a stream: the plan's ladder shaping freezes its output on
	// the admission pin and every later manifest-/segment-time call reads it back
	// verbatim, so a mid-stream drift of the mutable shaping inputs (complexity
	// class, capability, CMCD/av1 caps) cannot desync the manifest's ladder from
	// the segments' - the cache-hash invariant made structural rather than
	// discipline-held. Both optional (nil ⇒ always re-derive, the prior behaviour).
	admissionFrozenLadder func(key string) ([]domaintranscoding.HLSProfile, bool)
	admissionFreezeLadder func(key string, ladder []domaintranscoding.HLSProfile)
	// admissionNoteRoute is the pin's route-drift detector (NoteRoute). Optional.
	admissionNoteRoute func(key, routeIdentity string)
	// admissionForgetRefused drops the pin of a stream this handler just
	// refused, so its retry is planned afresh (ForgetRefused). Optional.
	admissionForgetRefused func(key string)

	// onDemand serves the copy rung straight from mkvgo's mp4.PlanHLS -
	// zero-storage, stateless, byte-identical HLS + DASH - when wired. It
	// supersedes copyProducer for video+audio copy-eligible requests whose
	// source packages verbatim (see planHLSEligible / transcode_ondemand.go);
	// everything else falls through to the ffmpeg pipeline unchanged. Wired
	// whatever transcoding.hls_ondemand says: packagerFlag decides per
	// playback, and a session the packager started keeps its resources after
	// the switch goes off. nil = not wired.
	onDemand apptranscoding.OnDemandPackager

	// playbackActivity is how this stateless path reports "someone is watching".
	// The packager spawns no ffmpeg session, so without a touch on every served
	// resource the server's whole anti-starvation machinery reads an mkvgo
	// viewer as an idle box and lets background workers fight them for the disk.
	// nil = not wired (no behaviour change).
	playbackActivity *apptranscoding.PlaybackActivity

	// castProgress derives watch progress from segments fetched on a CAST
	// token - the only playback signal once the sender's browser closes
	// (see cast_observe.go). nil = not wired.
	castProgress CastFetchObserver
	// castResume reads the saved position cast-next hands the receiver.
	castResume CastResumeReader
	// What follows a title cast from a playlist (cast_next_playlist.go).
	castPlaylists    castPlaylistReader
	castLibrary      castLibraryReader
	castSeriesTarget CastSeriesTarget

	// onDemandEncrypt AES-128-encrypts the on-demand rung's media segments
	// (behind transcoding.hls_ondemand_encrypt). Off by default; requires
	// hlsAESSecret. When on, no DASH manifest is emitted (AES-128 is HLS-only)
	// and no gapless concat is served.
	onDemandEncrypt bool
	// hlsAESSecret derives per-media AES-128 keys (HMAC(secret, mediaID)); the
	// /hls/{id}/key endpoint serves the derived key to authorised clients.
	hlsAESSecret []byte
	// hlsKeyRotateSegments, when > 0 (transcoding.hls_key_rotation_segments),
	// rotates the AES-128 key every N segments for forward secrecy. Each period
	// gets its own derived key, advertised as key?i=<n> and served by the key
	// endpoint. 0 = single key per media (the default).
	hlsKeyRotateSegments int
	// encryptedSegments bounds each client's encrypted media segments in
	// flight (maxEncryptedSegmentsPerClient); nil when encryption is off.
	encryptedSegments *clientSegmentGate
	// loadTestActive suspends encryptedSegments during a built-in load test,
	// whose simulated viewers all share one profile and so one gate key (the
	// streaming rate limiter stands aside the same way). nil: never active.
	loadTestActive func() bool
	// sharedAccount is the public demo, where every visitor holds the same
	// profile: the gate key then carries the client address too.
	sharedAccount bool

	// onDemandConcat serves a gapless multi-episode HLS session (mkvgo's
	// mp4.PlanConcat) when a master request opts in with ?gapless=1 (behind
	// transcoding.hls_ondemand_concat). nil = feature off, no behaviour
	// change - concat is purely additive on top of the single-episode
	// on-demand rung. See transcode_concat.go.
	onDemandConcat apptranscoding.ConcatPackager

	// onDemandTrackTrim (transcoding.hls_ondemand_track_trim) restricts the
	// on-demand master's audio to the single track ?audioTrack=/the profile's
	// language preference would resolve, instead of packaging every audio
	// track - a lighter master.m3u8 for a "MULTI" release with many dubs.
	// Video and subtitles are always kept in full; an explicit ?audioTrack=
	// switch still re-resolves and re-plans normally. Off by default, no
	// behaviour change.
	onDemandTrackTrim bool

	// qoeSink ingests CMCD telemetry from segment requests. Nil when QoE is
	// disabled (tests, dev without postgres). Record is non-blocking.
	qoeSink appqoe.EventSink

	// complexityRepo reads the per-title classification used to pick the
	// ABR ladder. Nil-safe - the ladder shaping falls back to
	// LadderFilmNormal when the repo isn't wired (dev w/o postgres) or
	// the row hasn't been classified yet.
	complexityRepo domaintranscoding.ComplexityRepo

	// capability reports the host's calibrated encode ceiling. Nil-safe:
	// the ladder shaping falls back to the safe 720p floor when the
	// service isn't wired (tests). Returns a fresh snapshot per call so
	// recalibration via the admin endpoint takes effect immediately -
	// no need to restart the server.
	capability func() domaintranscoding.HostCapabilitySnapshot

	// capOverride is the CMCD-feedback adaptive override service.
	// Returns (override, true) when an active override applies to the
	// source-class bucket - handler uses MIN(benchmark, override) as
	// the effective cap. Nil-safe so tests without the worker still
	// pass.
	capOverride func(sourceCodec string, sourceHeight int) (domaintranscoding.CapOverride, bool)

	// qoeDecision records the decision a master was served with on its
	// session (the per-session QoE route reads it). Nil: not recorded.
	qoeDecision QoEDecisionRecorder

	// hwAccelEnabled reports whether the hardware-transcode flag
	// (transcoding.hw_accel_enabled) is on. Read dynamically so an admin
	// toggle takes effect without a restart. Nil-safe (tests → software).
	hwAccelEnabled func() bool
	// av1Enabled gates AV1 as an OUTPUT codec (transcoding.av1_enabled). AV1 is
	// hardware-only for streaming, so even with HW the admin must opt in; nil or
	// false ⇒ a profile that prefers AV1 still transcodes to H.264.
	av1Enabled func() bool
	// av1MaxHeight caps the AV1 output ladder (transcoding.av1_max_height, 0 = no
	// cap). Applied to the shaped ladder when AV1 is the effective codec.
	av1MaxHeight func() int

	// hwTonemapEnabled gates GPU HDR->SDR tone-mapping (still requires the host to
	// have probed EncodeCapability.HWTonemap). Default on; EVEY_TRANSCODING_HW_TONEMAP=0
	// forces the software tonemap path. Nil-safe (nil/true → allowed).
	hwTonemapEnabled func() bool
	// hwLowPowerEnabled: admin opt-in for the Intel low-power encoder (transcoding.hw_low_power).
	hwLowPowerEnabled func() bool
	// expressibility is the builder's port the resolver consults (ADR-0030); nil = not wired.
	expressibility domaintranscoding.RouteExpressibility
	// maxVideoBitrateRemoteKbps: the ceiling for a public-IP client (0 = none);
	// userBitrate: the admin per-user limit, cached per user like the prefs.
	maxVideoBitrateRemoteKbps func() int
	// lanNetworks: the admin's LAN Networks, exempt from the remote ceiling.
	lanNetworks       func() []string
	userBitrate       UserBitrateGetter
	userBitrateLookup *pkgcache.TTLCache[int]
	// maxVideoBitrateKbps: server ceiling on the served video bitrate (0 = source).
	maxVideoBitrateKbps func() int

	// useFMP4 controls the segment container. fMP4 is the project default -
	// segments are ~30% smaller and the codecs string in the master playlist
	// matches what hls.js expects on modern Chromium/Firefox.
	useFMP4 bool

	// audioRenditionEnabled mirrors Cfg.Transcoding.AudioRenditionEnabled.
	// When false (default), the master playlist stays muxed audio+video
	// bit-for-bit and the audio rendition handlers respond 404. When true,
	// the master advertises EXT-X-MEDIA TYPE=AUDIO renditions per source
	// audio track and the dedicated audio pipeline serves them.
	audioRenditionEnabled bool

	// castWasmAudioEnabled gates the wasm-audio path FOR CAST RECEIVERS only
	// (browsers keep it: it is validated there and it is what plays Dolby
	// without a transcode). Default OFF.
	//
	// A low-end operator box died twice mid-film, ~2min30 in, with the sound working and
	// both memory figures we can read flat and tiny. The decoder
	// measured 3.13x real time on that box, so the path buys it NOTHING anyway -
	// the AAC rendition plays the same film with sound from the first second.
	// Until the death is explained, a TV does not run our wasm decoder, and the
	// operator can flip this back on without a deploy.
	castWasmAudioEnabled bool

	// copyFallbackRung mirrors Cfg.Transcoding.CopyFallbackRungEnabled: the
	// hybrid on-demand master advertises one low transcoded rung next to the
	// copy variant, so a player whose throughput collapses can drop to it
	// instead of freezing (the copy path has no other rung below the source
	// bitrate). Advisory-only until a player actually fetches that rung's
	// segments - only then does an encode session spawn.
	copyFallbackRung bool

	// audio handles the audio rendition routes (audio_T.m3u8 / init /
	// segment). Routed through the same /hls/{file} entry point so the
	// relative URLs the master playlist emits resolve correctly. Nil-safe
	// - dispatched paths 404 when unset (tests, no AudioOrch wired).
	audio *audioServe

	// segmentWaitTimeout caps how long the segment handler will block waiting
	// for ffmpeg to land a segment. Larger than expected encode time but
	// smaller than the user's patience for a 504. Default 15s.
	segmentWaitTimeout time.Duration

	// serverLang returns the server-level metadata language (cfg.Metadata.Language,
	// e.g. "en"). Used as the lowest-priority fallback for default audio track
	// resolution when neither the profile's audio_languages nor its locale
	// match any stream. Nil-safe - falls back to "en".
	serverLang func() string

	// mediaLookup / classLookup are SHORT-TTL caches for the per-segment hot
	// path: every segment request used to pay three DB round-trips
	// (GetMediaItem + GetMediaStreams + complexity Get) for values that are
	// stable across a playback burst. 10 s of staleness is harmless - the
	// access/parental checks still run live per request, and a mid-playback
	// metadata change converging one burst later is the same tolerance the
	// manifest/segment pair already has. Cached values are SHARED between
	// requests: treat them as immutable. Nil-safe (hand-built test handlers
	// keep the direct fetch path).
	mediaLookup *pkgcache.TTLCache[cachedMediaLookup]
	classLookup *pkgcache.TTLCache[domaintranscoding.ComplexityEntry]
	// prefsLookup caches the per-profile transcoding preferences (up to 2 DB
	// round-trips per load) for the same burst window: during playback every
	// segment request re-resolves the plan, and the prefs behind it are
	// stable across a burst. Same 10 s staleness tolerance as mediaLookup -
	// a preference change converges one burst later. Keyed by profile ID;
	// cached values are SHARED between requests: treat them as immutable
	// (consumers mutate their own value copy only).
	prefsLookup *pkgcache.TTLCache[apptranscoding.TranscodingPreferences]
}

// subtitlePrewarmLang is the language to extract FIRST: the caller's own
// subtitle preference when they have one, else their audio preference, which is
// the language whose forced track a file usually carries. Empty means "file
// order", which is what the subtitle menu shows anyway.
func (h *hlsVODServe) subtitlePrewarmLang(ctx context.Context) string {
	claims := HTTPClaimsFromContext(ctx)
	if claims == nil || claims.ProfileID == "" || h.profilePrefs == nil {
		return ""
	}
	prefs, err := h.profilePrefs.GetProfilePreferences(ctx, claims.ProfileID)
	if err != nil || prefs == nil {
		return ""
	}
	for _, key := range []string{"subtitle_languages", "audio_languages"} {
		if v := strings.TrimSpace(strings.Split(prefs[key], ",")[0]); v != "" {
			return v
		}
	}
	return ""
}

func (h *hlsVODServe) profilePrefsFor(ctx context.Context, profileID string) apptranscoding.TranscodingPreferences {
	if profileID == "" || h.prefsLookup == nil {
		return loadProfilePrefs(ctx, h.profilePrefs, profileID)
	}
	if p, ok := h.prefsLookup.Get(profileID); ok {
		return p
	}
	p := loadProfilePrefs(ctx, h.profilePrefs, profileID)
	h.prefsLookup.Set(profileID, p, mediaLookupTTL)
	return p
}

// cachedMediaLookup is one mediaLookup entry: the item and its streams as
// resolved together (never cache one without the other - the fingerprint
// derives from both).
type cachedMediaLookup struct {
	item    *domainlibrary.MediaItem
	streams []*domainlibrary.MediaStream
	// segmentMs is copySegmentMs(item, streams), worked out once with the
	// lookup instead of on every playlist and segment request.
	segmentMs int64
}

const (
	mediaLookupTTL = 10 * time.Second
	mediaLookupMax = 256
)

// ceilingHitContainerMargin lifts the P3 ceiling-hit threshold above the sum of
// the rung's video + audio bitrates to absorb the segment container overhead
// (fMP4/TS muxing), so overhead alone never counts as the video encoder pinning
// its ceiling. See serveSegment.
const ceilingHitContainerMargin = 1.05

// vodSegmentNameRE parses the on-the-wire segment file name and returns the
// (variantIdx, segmentIdx, isInit, ext) tuple. Strict: any other shape 404s.
// The index is \d+ (not \d{3}): ffmpeg's hls_segment_filename only zero-pads to
// a 3-digit MINIMUM, so segment 1000+ (≥ ~50 min at 3s/seg) is 4 digits - a
// \d{3} cap 404'd all deep-resume / long-playback segments.
var vodSegmentNameRE = regexp.MustCompile(`^stream_(\d+)(?:_(\d+)|_init)\.(ts|m4s|mp4)$`)

// vodVariantNameRE matches the sub-playlist file name.
var vodVariantNameRE = regexp.MustCompile(`^stream_(\d+)\.m3u8$`)

// audioPlaylistNameRE matches the audio rendition sub-playlist
// (audio_T.m3u8) the master references.
var audioPlaylistNameRE = regexp.MustCompile(`^audio_(\d+)\.m3u8$`)

// audioSegmentNameRE matches an audio rendition segment file
// (audio_T_NNN.m4s) or its init segment (audio_T_init.mp4). Index is \d+ for
// the same reason as vodSegmentNameRE: deep offsets exceed 3 digits.
var audioSegmentNameRE = regexp.MustCompile(`^audio_(\d+)(?:_(\d+)|_init)\.(m4s|mp4)$`)

// serveHTTP is the single dispatch entry point for `/hls/{file}`. It splits
// master vs sub-playlist vs segment by file name and delegates.
func (h *hlsVODServe) serveHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracing.StartSpan(r.Context(), "http.transcode.HLSVOD")
	defer span.End()
	r = r.WithContext(ctx)

	mediaID := r.PathValue("id")
	file := r.PathValue("file")
	span.SetAttributes(attribute.String("media.id", mediaID), attribute.String("hls.file", file))

	// commonAuth resolves the media item (and its streams) on its way through
	// the access checks. Passing them down to the per-file handlers prevents
	// each downstream function from re-fetching - one master + one variant +
	// one segment request used to fan out to 9 DB hits, now down to 3.
	item, streams, ok := h.commonAuth(w, r, mediaID, span)
	if !ok {
		return
	}
	// A file stored in one-track blocks is served by the packager alone (mkvgo
	// 0.33 reads it track by track, ~2x the file instead of 46x); ffmpeg
	// force-flushes its audio minutes late. Everything but the entry points
	// and the packager's own resources stays refused.
	if item.File.NeedsRemux() && !blockOrderedServable(file) && !checkPlayable(w, item) {
		span.SetStatus(codes.Error, "file needs remux")
		return
	}

	switch {
	case file == "master.m3u8":
		// A playback starts here: the packaging switches are read now and
		// stamped onto the request, the session keeps them (transcode_serving_gates.go).
		h.serveMaster(w, h.stampServingGates(r), mediaID, item, streams, span)
	case file == "key":
		// AES-128 key for the on-demand encrypted rung (EXT-X-KEY URI="key").
		// Access already enforced by commonAuth above.
		h.serveHLSKey(w, r, mediaID, span)
	case file == "bitrate-test":
		// Opaque bytes the cast receiver times to measure its own stack
		// before asking for a fitted master (?maxKbps=).
		h.serveBitrateTest(w, r)
	case strings.HasPrefix(file, concatPrefix):
		// Gapless multi-episode session (mp4.PlanConcat): every prefixed
		// sub-resource (cc_playlist.m3u8, cc_p0/seg00001.m4s, cc_audio1.m3u8...)
		// the concatenated master references. 404 when the feature is off / the
		// chain no longer resolves.
		h.serveConcatResource(w, r, mediaID, file, item, span)
	case file == "manifest.mpd":
		// The DASH entry point: the packager's manifest when the plan's video
		// engine is mkvgo, the plan-declared one over the ffmpeg fragments
		// otherwise (see serveManifestMPD).
		h.serveManifestMPD(w, h.stampServingGates(r), mediaID, item, streams, span)
	case strings.HasPrefix(file, onDemandPrefix):
		// On-demand copy rung (mp4.PlanHLS): every prefixed sub-resource
		// (od_playlist.m3u8, od_seg00001.m4s, od_audio1.m3u8, od_init.mp4,
		// od_sub1.vtt …) the plan's manifests reference. 404 when the feature
		// is off / the source can't be packaged.
		h.serveOnDemandResource(w, r, mediaID, file, item, streams, span)
	case vodVariantNameRE.MatchString(file):
		h.serveVariant(w, r, mediaID, file, item, streams, span)
	case vodSegmentNameRE.MatchString(file):
		h.serveSegment(w, r, mediaID, file, item, streams, span)
	case audioPlaylistNameRE.MatchString(file):
		h.dispatchAudioPlaylist(w, r, mediaID, file, item, streams, span)
	case audioSegmentNameRE.MatchString(file):
		h.dispatchAudioSegment(w, r, mediaID, file, item, streams, span)
	default:
		span.SetStatus(codes.Error, "unknown hls path")
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
	}
}

// dispatchAudioPlaylist + dispatchAudioSegment are tiny adapters: they parse
// the file name the master playlist emitted (audio_T.m3u8 / audio_T_NNN.m4s
// / audio_T_init.mp4) and forward to the audio handler with explicit ints.
// We can't register `/api/v1/media/{id}/audio_{trackIdx}.m3u8` as a separate
// route - Go 1.22+ ServeMux refuses wildcards that don't cover a whole
// path segment - and we don't want to either, because the URLs the manifest
// emits are *relative* to /hls/master.m3u8 and thus resolve into /hls/{file}.
func (h *hlsVODServe) dispatchAudioPlaylist(w http.ResponseWriter, r *http.Request, mediaID, file string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	if h.audio == nil {
		span.SetStatus(codes.Error, "audio rendition not wired")
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	m := audioPlaylistNameRE.FindStringSubmatch(file)
	trackIdx := atoiIndex(m[1])
	copyCodec := h.audioRenditionCopyCodec(r, item, streams, trackIdx)
	h.audio.servePlaylistFile(w, r, mediaID, trackIdx, renditionTimelineShiftSec, copyCodec)
}

func (h *hlsVODServe) dispatchAudioSegment(w http.ResponseWriter, r *http.Request, mediaID, file string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	if h.audio == nil {
		span.SetStatus(codes.Error, "audio rendition not wired")
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	m := audioSegmentNameRE.FindStringSubmatch(file)
	trackIdx := atoiIndex(m[1])
	if m[2] == "" {
		// _init.mp4
		h.audio.serveInitFile(w, r, mediaID, trackIdx, renditionTimelineShiftSec, h.audioRenditionCopyCodec(r, item, streams, trackIdx))
		return
	}
	segIdx := atoiIndex(m[2])
	h.audio.serveSegmentFile(w, r, mediaID, trackIdx, segIdx, renditionTimelineShiftSec, h.audioRenditionCopyCodec(r, item, streams, trackIdx))
}

// commonAuth runs auth + access + parental and resolves the media item +
// streams. Returns (item, streams, true) to continue, (nil, nil, false) after
// writing an error response to abort. Resolving the media item here lets the
// per-file handlers avoid re-fetching downstream.
func (h *hlsVODServe) commonAuth(w http.ResponseWriter, r *http.Request, mediaID string, span trace.Span) (*domainlibrary.MediaItem, []*domainlibrary.MediaStream, bool) {
	if st, ok := StreamTokenFromContext(r.Context()); ok {
		if st.MediaItemID != shared.MediaItemID(mediaID) {
			span.SetStatus(codes.Error, "stream token media mismatch")
			http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
			return nil, nil, false
		}
	}
	claims := HTTPClaimsFromContext(r.Context())

	// Hot-path cache: segment requests arrive every few seconds during
	// playback and each used to re-fetch the item + streams from the DB. The
	// ACCESS checks below always run live - only the media lookup is cached.
	var item *domainlibrary.MediaItem
	var streams []*domainlibrary.MediaStream
	cached := false
	if h.mediaLookup != nil {
		if c, ok := h.mediaLookup.Get(mediaID); ok {
			item, streams, cached = c.item, c.streams, true
		}
	}
	if !cached {
		var err error
		item, err = h.libSvc.GetMediaItem(r.Context(), mediaID)
		if err != nil || item.File == nil || item.File.Path == "" {
			if err != nil {
				span.RecordError(err)
			}
			span.SetStatus(codes.Error, "media item not found")
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return nil, nil, false
		}
	}
	if !checkLibraryAccess(r.Context(), w, claims, item.LibraryID, h.libraryAccess) {
		span.SetStatus(codes.Error, "library access denied")
		return nil, nil, false
	}
	if !checkParental(r.Context(), w, claims, item, h.parental) {
		span.SetStatus(codes.Error, "parental restricted")
		return nil, nil, false
	}
	if !cached {
		var err error
		streams, err = h.libSvc.GetMediaStreams(r.Context(), mediaID)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "streams resolve failed")
			logInternal(r.Context(), "hls: get media streams", err)
			http.Error(w, `{"message":"internal error"}`, http.StatusInternalServerError)
			return nil, nil, false
		}
		if h.mediaLookup != nil {
			h.mediaLookup.Set(mediaID, cachedMediaLookup{item: item, streams: streams, segmentMs: copySegmentMs(item, streams)}, mediaLookupTTL)
		}
	}
	return item, streams, true
}

func (h *hlsVODServe) serveMaster(w http.ResponseWriter, r *http.Request, mediaID string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	// Catches the startup CMCD payload (?CMCD=su,sid=...,ot=m) - the first
	// thing every player sends. Useful for "time to first frame" admin views.
	h.ingestCMCD(r, mediaID, 0, 0, false, true, false)

	// Absent = a start at 0, remembered as such so the variant fetch that
	// follows still warms its rafale.
	sec, _ := startSecondsHint(r)
	h.startHints.remember(startHintKey(r, mediaID), sec, time.Now())
	h.firstSegment.arm(startHintKey(r, mediaID), time.Now())

	// ONE resolution: decision, route, shaped ladder, fingerprint and the
	// delivery strategy - which engine carries the video and the audio. From
	// here the adapter EXECUTES plan.Delivery; it picks no engine of its own,
	// and every step below (prewarm gate, subtitle renditions, master) reads
	// this plan rather than resolving its own.
	rp, err := h.probePlan(r, mediaID, item, streams)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}

	// Playback is starting: begin filling the subtitle cache. Deliberately
	// here, on the master playlist, because that is the earliest moment the
	// server knows a specific film is about to be watched - and it is a request
	// every client makes exactly once per session. The prewarmer waits for the
	// picture to have its head start before touching the disk, and drops the
	// job rather than delay this response.
	// A browser or a native app on a file the packager subtitles reads the
	// renditions segment by segment and opens /subtitle only for a track the
	// packager does not serve, so it gets the index alone: the packager reads
	// that one, and without it each subtitle track followed walks the whole
	// film again. The full extraction into the WebVTT cache would be a read of
	// the film nobody uses. The cast receiver keeps the full head start.
	// Nor for a simulated viewer of the load test (X-Evey-Load-Test, set by
	// internal/app/loadtest): a run queued 32 full reads that went on at full
	// speed long after it ended. The header only ever skips a
	// convenience, so a client faking it costs itself, nobody else.
	if h.subtitlePrewarm != nil && item != nil && item.File != nil && r.Header.Get("X-Evey-Load-Test") == "" {
		packagerServes := readsSubtitleRenditions(r.UserAgent()) && len(h.planSubtitleRenditions(r, mediaID, item, streams, rp)) > 0
		if packagerServes {
			h.subtitlePrewarm.EnqueueIndex(mediaID, item.File.Path, streams)
		} else {
			h.subtitlePrewarm.Enqueue(mediaID, item.File.Path, streams, h.subtitlePrewarmLang(r.Context()))
		}
	}

	// Gapless multi-episode session: only when the request opts in
	// (?gapless=1). Falls through (feature off / not requested / chain too
	// short / incompatible episode) to the normal single-episode paths below,
	// unchanged.
	if h.serveConcatMaster(w, r, mediaID, item, rp, span) {
		h.recordQoEDecision(r, mediaID, item, streams, rp, false)
		return
	}
	// fallback names why a plan's engine could not be served (a source the
	// packager cannot build, a hybrid master that failed): a RUNTIME outcome,
	// counted and logged; the plan stays as resolved and the ffmpeg path
	// below serves it.
	fallback := ""
	if !packagerCarriesWhole(item, rp) && !checkPlayable(w, item) {
		span.SetStatus(codes.Error, "file needs remux")
		return
	}
	switch {
	case rp.Plan.Delivery.Audio == apptranscoding.EngineClient:
		// Browser wasm audio: a VIDEO-ONLY master whose audio the client
		// decodes itself (ac3go wasm) from an out-of-band rendition.
		var served bool
		if served, fallback = h.serveWasmAudioMaster(w, r, mediaID, item, streams, rp, span); served {
			h.recordQoEDecision(r, mediaID, item, streams, rp, false)
			return
		}
	case rp.Plan.Delivery.Video == apptranscoding.EngineMkvgo:
		// The packager's presentation (whole, or the hybrid master with
		// Evey's audio renditions): stateless, byte-identical, DASH included.
		var served bool
		if served, fallback = h.servePackagerMaster(w, r, mediaID, item, streams, rp, span); served {
			h.recordQoEDecision(r, mediaID, item, streams, rp, false)
			return
		}
	}
	if !checkPlayable(w, item) {
		// Block-ordered, and the packager could not serve it after all.
		span.SetStatus(codes.Error, "file needs remux")
		return
	}

	// The ffmpeg path serves this plan (its strategy, or the fallback of one
	// the packager could not build). Serving binds this token to the plan's
	// hash and reclaims the one it left (resolvePlan's side of probePlan).
	r, rp = h.planAsServed(r, mediaID, item, streams, rp)
	h.reclaimSupersededHash(r, mediaID, rp)
	h.recordQoEDecision(r, mediaID, item, streams, rp, true)

	// Tell a viewer the host is full BEFORE their player parses a ladder it can
	// never fetch - the only signal a native mobile/TV player ever sees. Probed
	// against the CHEAPEST rung: a master is refused only when no quality at
	// all fits, never merely because the tallest one does not.
	if h.shedIfHostFull(w, r, mediaID, item, streams, rp, fingerprintHeights) {
		return
	}

	in, err := h.buildManifestInputWith(r, mediaID, item, streams, rp)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}
	// Even under an encoder the text subtitles come from the packager: the
	// transcode timeline is the source's, so the windowed cues line up.
	in.SubtitleRenditions = h.planSubtitleRenditions(r, mediaID, item, streams, rp)
	if !rp.IsCopy {
		// One line and one counter per transcode master: what a copy would have
		// needed (the reason list) is the backlog of the free path.
		cause := apptranscoding.TranscodeCause(rp.Decision, streams)
		metrics.HLSVODTranscodeSessions.WithLabelValues(cause).Inc()
		slog.InfoContext(r.Context(), "hls-vod: transcode master served",
			slog.String("media_id", mediaID),
			slog.String("cause", cause),
			slog.String("reasons", strings.Join(rp.Decision.TranscodeReasons, ",")),
			slog.String("video_codec", rp.Plan.VideoCodec),
			slog.String("hw_accel", rp.Plan.HWAccel))
	}

	out, err := h.manifestGen.Master(in)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "manifest master")
		logInternal(r.Context(), "hls: master manifest", err)
		http.Error(w, `{"message":"manifest error"}`, http.StatusInternalServerError)
		return
	}

	h.checkDelivery(r, mediaID, rp, apptranscoding.DeliveryPath{VideoCopy: rp.IsCopy, VideoEngine: apptranscoding.EngineFFmpeg, AudioEngine: apptranscoding.EngineFFmpeg}, fallback)

	setCORSHeaders(w, r, "")
	// The ffmpeg pipeline family serves this master (its ladder may mix copy
	// and transcode rungs - segments carry the precise value). Counterpart of
	// the mkvgo tag in servePlanResourceData; lets the load test and a curl
	// tell the serving machinery at a glance.
	w.Header().Set("X-Evey-Served-By", "ffmpeg")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(out))

	// The decision hash rides the log line: it names the ffmpeg sessions and
	// the cache directory this master's segments resolve to. During an
	// incident, correlating "master served, 3 profiles" with the
	// sessions that actually ran took inference - one field ends that. Same
	// value the manifest just sealed into its URIs.
	slog.Info("hls-vod: master served",
		slog.String("media_id", mediaID),
		slog.Int("profiles", len(in.Profiles)),
		slog.Int("segments_per_variant", in.SegmentCount()),
		slog.String("fp", in.FingerprintHash),
	)
}

// readsSubtitleRenditions: a client that follows the packager's subtitle
// renditions around the playhead - the web player, the phone and television
// apps (EveyMobile, EveyTV) and the television web app all do. The cast
// receiver (CrKey) is left out and keeps the WebVTT head start.
func readsSubtitleRenditions(ua string) bool {
	return !strings.Contains(ua, "CrKey")
}

// checkDelivery holds the adapter to the plan. The path SERVED is compared
// with the strategy the plan DECIDED (PlaybackPlan.Delivery, projected as a
// ServingPath):
//   - a declared fallback (the packager could not build the source, a hybrid
//     master failed) is a RUNTIME outcome: counted per reason and logged,
//     the plan untouched - never a new decision;
//   - a difference with no fallback declared is an adapter that picked an
//     engine on its own: an invariant violation, counted on a counter that
//     must stay at zero.
func (h *hlsVODServe) checkDelivery(r *http.Request, mediaID string, rp *requestPlan, served apptranscoding.DeliveryPath, fallback string) {
	if rp == nil {
		return
	}
	planned := rp.Plan.Delivery.Planned(rp.Plan.Route)
	label := func(p apptranscoding.DeliveryPath) string {
		v := "transcode"
		if p.VideoCopy {
			v = "copy"
		}
		return v + "/" + string(p.VideoEngine) + "+" + string(p.AudioEngine)
	}
	if fallback != "" {
		metrics.HLSVODDeliveryFallbacks.WithLabelValues(fallback).Inc()
		slog.WarnContext(r.Context(), "hls-vod: the plan's delivery could not be served, the ffmpeg path took it (runtime fallback, the plan stands)",
			slog.String("media_id", mediaID), slog.String("fallback", fallback), slog.String("planned", label(planned)), slog.String("served", label(served)))
		return
	}
	if planned == served {
		return
	}
	metrics.HLSVODDeliveryDisagreements.WithLabelValues(label(planned), label(served)).Inc()
	slog.ErrorContext(r.Context(), "hls-vod: delivery served differs from the plan's strategy with no fallback declared - the adapter re-decided (invariant)",
		slog.String("media_id", mediaID), slog.String("planned", label(planned)), slog.String("served", label(served)))
}

// videoBackendLabel names the encoder backend of a transcode rung.
func videoBackendLabel(hwAccel string) string {
	if hwAccel == "" {
		return "software"
	}
	return hwAccel
}

// refuseStaleFP compares the fp the manifest sealed into this URL against the
// decision hash of THIS moment. A mismatch means the ladder reshaped since the
// player fetched its master (capability flap, admission pin gone cold): the
// URL's index now names a DIFFERENT rendition, and serving it would hand the
// decoder a stranger's bytes - a rainbow screen. Refuse with 410;
// the player refetches the master and rebuilds coherently. A URL with no fp
// (pre-feature client, cached link) is served as before: degrade open.
//
// The WARN is as valuable as the refusal: it is the direct detector of a
// ladder that moved under a live player, which previously left no trace.
func (h *hlsVODServe) refuseStaleFP(w http.ResponseWriter, r *http.Request, currentFP, mediaID, file string) bool {
	sealed := r.URL.Query().Get("fp")
	if sealed == "" || currentFP == "" || sealed == currentFP {
		return false
	}
	slog.WarnContext(r.Context(), "hls-vod: stale rendition URL refused (the ladder moved under a live player)",
		slog.String("media_id", mediaID),
		slog.String("file", file),
		slog.String("sealed_fp", sealed),
		slog.String("current_fp", currentFP),
	)
	w.Header().Set("X-Evey-Error", "stale_rendition")
	http.Error(w, `{"message":"this URL belongs to a reshaped playback session; refetch the master playlist"}`, http.StatusGone)
	return true
}

// atoiIndex parses a numeric URL segment that has already matched a `\d+`
// route pattern, so the only way it can fail is OVERFLOW - a caller sending
// stream_99999999999999999999.m3u8. strconv.Atoi returns its range error along
// with 0, and every call site here used to discard it, so an overflowing index
// silently became index 0: the bounds check downstream passed and the server
// served rendition 0 instead of answering 404.
//
// Returns -1 on failure so a bounds check rejects it, whatever the caller's
// upper limit is.
func atoiIndex(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func (h *hlsVODServe) serveVariant(w http.ResponseWriter, r *http.Request, mediaID, file string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	m := vodVariantNameRE.FindStringSubmatch(file)
	profileIdx := atoiIndex(m[1])

	// Catches CMCD on variant playlist fetches (typical when the player ABR
	// switches renditions). Helps the dashboard count switch frequency.
	h.ingestCMCD(r, mediaID, profileIdx, 0, false, false, true)

	// One plan resolution serves everything below: the stale-URL seal, the
	// copy-rung gate, the producer pick, the shed probe and the pre-warm all
	// read the same decision/fingerprint by construction.
	rp, err := h.resolvePlan(r, mediaID, item, streams)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}

	in, err := h.buildManifestInputWith(r, mediaID, item, streams, rp)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}
	if h.refuseStaleFP(w, r, rp.FPHash, mediaID, file) {
		span.SetStatus(codes.Error, "stale rendition url")
		return
	}
	if profileIdx < 0 || profileIdx >= len(in.Profiles) {
		span.SetStatus(codes.Error, "variant idx out of range")
		http.Error(w, `{"message":"variant not found"}`, http.StatusNotFound)
		return
	}

	// Copy/remux rung: when the selected producer owns its playlist (ffmpeg's
	// keyframe-aligned mux), serve THAT - its segment boundaries differ from the
	// precalculated generator's. Otherwise fall through to the precalculated
	// VOD manifest (the transcode path, unchanged).
	var out string
	served := false
	// Serve the producer's OWN playlist ONLY for a copy request. The
	// ManifestProvider assertion is structural (on the type): the software
	// TRANSCODE producer now also has a Manifest method, so without this gate
	// serveVariant would call it on the transcode path where copyPlanner is nil
	// and 500. Gating on the copy decision makes transcode fall through to the
	// precalculated manifest, unchanged.
	if rp.IsCopy {
		if producer := h.producerForPlan(rp); producer != nil {
			if mp, ok := producer.(apptranscoding.ManifestProvider); ok {
				data, mErr := mp.Manifest(r.Context(), rp.FP)
				if mErr != nil {
					span.RecordError(mErr)
					span.SetStatus(codes.Error, "copy manifest")
					logInternal(r.Context(), "hls: copy manifest", mErr)
					http.Error(w, `{"message":"manifest error"}`, http.StatusInternalServerError)
					return
				}
				// The copy manifest emits BARE segment URIs. Re-bake the same
				// auth + decision suffix the generator's playlists carry:
				// without it the segment requests arrive with no token (401 for
				// native players that don't hold the evey_hls cookie) and no
				// codec/hdr caps - makeDecision then re-derives a TRANSCODE
				// fingerprint and spawns a parallel ffmpeg re-encode whose
				// bytes contradict the master's copy CODECS.
				out, served = rebakeManifestURIs(string(data), apptranscoding.QuerySuffixFor(in)), true
			}
		}
	}
	if !served {
		v, err := h.manifestGen.Variant(in, profileIdx)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "manifest variant")
			logInternal(r.Context(), "hls: variant manifest", err)
			http.Error(w, `{"message":"manifest error"}`, http.StatusInternalServerError)
			return
		}
		out = v
	}

	// Shed EARLY, while the player has not yet committed to this stream. The
	// segment route is the authoritative gate, but by then a native player is
	// already buffering and can only surface "playback failed". Probing here
	// lets every client - including mobile/TV, whose players never expose a
	// segment's status code - tell the viewer plainly what is happening.
	//
	// Advisory by construction: two viewers can both pass this probe and race
	// at spawn. That is fine; the loser is shed at the segment, as before.
	// Probe with the rung actually requested: that is what the session about to
	// spawn will encode.
	if h.shedIfHostFull(w, r, mediaID, item, streams, rp, func(fp apptranscoding.DecisionFingerprint) []int {
		if profileIdx >= 0 && profileIdx < len(fp.Profiles) {
			return []int{fp.Profiles[profileIdx].Height}
		}
		return fingerprintHeights(fp)
	}) {
		return
	}

	setCORSHeaders(w, r, "")
	w.Header().Set("X-Evey-Served-By", "ffmpeg")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(out))

	// Cold-start optimization: kick off the rafale NOW, before the player
	// has even parsed the variant playlist and asked for seg 0. Saves the
	// client → server → client round-trip (~50-200 ms) and, more
	// importantly, gives ffmpeg a head start on the slow decode path. On
	// 4K HEVC sources the segment 0 wall-clock dominates startup latency;
	// without this hint ffmpeg only starts when the .m4s request arrives.
	// PreWarm runs in a goroutine bound to the orchestrator's shutdownCtx
	// so Close() cancels every in-flight pre-warm (clean test teardown).
	// At the announced start position when the master carried one.
	// No fresh master = a mid-viewing refetch: the segment request spawns at
	// the right place, a warm-up here would only open an encoder at 0.
	if producer := h.producerForPlan(rp); producer != nil {
		if seg, ok := h.prewarmSegment(startHintKey(r, mediaID), in.DurationSec, h.segmentAtFor(r.Context(), rp, mediaID), time.Now()); ok {
			producer.PreWarm(rp.FP, profileIdx, seg)
		}
	}
}

func (h *hlsVODServe) serveSegment(w http.ResponseWriter, r *http.Request, mediaID, file string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	m := vodSegmentNameRE.FindStringSubmatch(file)
	variantIdx := atoiIndex(m[1])
	isInit := m[2] == ""
	var segmentIdx int
	if !isInit {
		segmentIdx = atoiIndex(m[2])
	}

	// Resolve the playback plan ONCE, fingerprint included, BEFORE resolving
	// the producer: the fingerprint's shaping creates/refreshes the admission
	// pin (route + ceiling), and the producer choice must read that same pin.
	// Resolving the producer first left a hole on a cold-pin segment request
	// (a player arriving without a prior master, or right after a restart):
	// the producer was picked on the natural route while the fingerprint
	// spilled to software - correct bytes and billing, but the wrong machine
	// ran the session. Every consumer below (bound check, seal, producer,
	// segment key) reads this same resolution.
	rp, err := h.resolvePlan(r, mediaID, item, streams)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}

	// Bound segmentIdx against the media duration so a forged stream_N_99999.m4s
	// can't spawn an `ffmpeg -ss <past-the-end>` (fast exit, but 25-60s of
	// cache.Wait + session-slot churn per request). This applies ONLY to the
	// transcode ladder, whose segments are exactly ManifestSegmentSeconds long,
	// so ceil(dur/grid) is the EXACT segment count and any index >= it is forged.
	//
	// The COPY rung must be excluded: it cuts on source keyframes, which are
	// routinely SHORTER than the grid (sub-3s GOPs are common), so it lists MORE
	// segments than ceil(dur/grid). A grid bound here false-404'd the tail of
	// every such copy stream - e.g. a 51:48 h264 source with ~2.7s GOPs lists
	// 1146 segments but ceil(dur/3s)+1 = 1038, killing the last ~5 min at 46:43.
	// The copy path range-checks a forged index cheaply downstream via the plan's
	// len(segs) (software_producer startSession) with no ffmpeg -ss spawn, so it
	// needs no pre-bound here.
	if !isInit && item.File != nil {
		if durMs := item.File.Duration.Milliseconds(); durMs > 0 && !rp.IsCopy {
			maxSeg := rp.FP.Grid.SegmentCount(durMs) // exact transcode segment count
			if segmentIdx >= maxSeg {
				span.SetStatus(codes.Error, "segment index past media end")
				http.Error(w, `{"message":"segment index out of range"}`, http.StatusNotFound)
				return
			}
		}
	}
	// Cast progress: a transcode-ladder segment fetched on a cast token is the
	// receiver advancing through the film. The ladder's grid is EXACT (fixed
	// 3s segments), so end = (idx+1) x grid. The COPY rung is deliberately NOT
	// observed here: it cuts on source keyframes with no grid, and grid math
	// can overshoot the real position by minutes (see cast_observe.go).
	if !isInit && !rp.IsCopy {
		durMs := int64(0)
		if item.File != nil {
			durMs = item.File.Duration.Milliseconds()
		}
		observeCastFetch(r, h.castProgress, transcodeSegEndMs(segmentIdx, rp.FP.Grid.SegmentSeconds(), durMs))
	}

	// CMCD ingest (CTA-5004). Parsed and shipped to the QoE sink before we
	// do anything that can 5xx - we want telemetry even on failure paths.
	// Sink is non-blocking; an absent payload is the no-op common case.
	h.ingestCMCD(r, mediaID, variantIdx, segmentIdx, isInit, false, false)

	fp := rp.FP
	// The seal check runs BEFORE any producer/cache work: a stale URL must not
	// spawn a rafale for a ladder the player is no longer holding, and above
	// all must not serve bytes from a rendition its init segment never named.
	if h.refuseStaleFP(w, r, rp.FPHash, mediaID, file) {
		span.SetStatus(codes.Error, "stale rendition url")
		return
	}

	// Resolve the producer for this request (software vs hardware) ONCE so the
	// EnsureSegmentRange calls, the client-hint, and the wait budget all target
	// the same machine - and the same one the ladder was shaped for. Falls back
	// to the orchestrator when no selector is wired (degenerate setups).
	producer := h.producerForPlan(rp)
	if producer == nil {
		span.SetStatus(codes.Error, "no stream producer wired")
		http.Error(w, `{"message":"transcode unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	// Phase 3 feedback loop: forward the CMCD signal to the producer so it can
	// wake up a paused ffmpeg on starvation and stretch the prefetch window when
	// the client has a fat buffer. NEVER changes which variant is served - that's
	// the player's call.
	h.notifyProducerHint(producer, r, mediaID, variantIdx, segmentIdx)

	// Bound variantIdx against the actual rung count: a forged stream_99_000.m4s
	// would otherwise reach EnsureSegmentRange. The software producer range-checks
	// it, but the HW orchestrator spawns a rafale that never writes stream_99_* →
	// the client eats a full WaitBudget (~25s) + one wasted session before 503.
	if variantIdx < 0 || variantIdx >= len(fp.Profiles) {
		span.SetStatus(codes.Error, "variant idx out of range")
		http.Error(w, `{"message":"variant index out of range"}`, http.StatusNotFound)
		return
	}

	// Ensure ffmpeg is producing the right rafale. Async - we then block on
	// SegmentCache.Wait below for the specific file. Init segments piggyback
	// on the first rafale (they are produced alongside segment 0 by fMP4 hls
	// muxer). ErrCapacityExceeded is hardware-only (the orchestrator's global
	// rafale cap); ErrVideoCapacityExhausted can come from EITHER producer (the
	// shared VideoSessionLimiter, gating only sessions that actually encode
	// video - never a video-copy/remux session).
	ensureSeg := segmentIdx
	if isInit {
		// Init segments are emitted alongside the first rafale for this rung.
		// Pass variantIdx so in single-variant mode the correct per-rung session
		// is created (or reused). In multi-variant mode variantIdx is forwarded
		// but the session covers all rungs anyway.
		// Every rafale writes the same init, so ensure it where playback is:
		// ensuring segment 0 opened, or kept alive, a second GPU encoder at 0
		// next to the one being drained.
		durSec := 0.0
		if item.File != nil {
			durSec = item.File.Duration.Seconds()
		}
		ensureSeg = h.initSegment(startHintKey(r, mediaID), rp.FPHash, durSec, h.segmentAtFor(r.Context(), rp, mediaID), time.Now())
	} else {
		h.livePositions.rememberWithin(rp.FPHash, segmentIdx, time.Now(), livePositionTTL)
	}
	key := apptranscoding.SegmentKey{
		DecisionHash: rp.FPHash,
		VariantIdx:   variantIdx,
		SegmentIdx:   segmentIdx,
		IsInit:       isInit,
	}
	// Disk guard (belt and braces): before spawning ffmpeg for a segment that is
	// not already on disk, confirm the cache filesystem can hold it. A full cache
	// otherwise spawns an encoder that dies on ENOSPC and the next request spawns
	// another - a respawn storm. AdmitWrite fails open, gates only
	// a NON-copy, MISSING segment, and a cached segment is served below regardless.
	if !rp.IsCopy && !h.cache.IsReady(key, fp.UseFMP4) {
		if err := h.cache.AdmitWrite(); errors.Is(err, apptranscoding.ErrCacheFull) {
			slog.WarnContext(r.Context(), "hls-vod: transcode cache full, shedding segment",
				slog.String("media_id", mediaID), slog.Int("variant", variantIdx), slog.Int("seg", segmentIdx))
			writeShed(w, ErrCodeCacheFull, cacheFullRetryAfterSec, "transcode cache filesystem is full; make room or raise the cache budget")
			return
		}
	}
	if err := producer.EnsureSegmentRange(r.Context(), fp, variantIdx, ensureSeg); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "ensure segment range")
		if errors.Is(err, apptranscoding.ErrRungBusy) {
			// A cross-rung ABR probe while the viewer's rung is actively
			// encoding: answered FAST so the player abandons the up-switch
			// (Shaka blacklists the variant briefly) instead of hanging the
			// wait budget and churning the active encoder.
			slog.InfoContext(r.Context(), "hls-vod: refusing cross-rung probe, active rung protected",
				slog.String("media_id", mediaID),
				slog.Int("variant", variantIdx),
				slog.Int("seg", segmentIdx))
			writeTooManyStreams(w, 5, "another rung of this title is actively encoding")
			return
		}
		if errors.Is(err, apptranscoding.ErrCapacityExceeded) {
			// Host at its global transcode cap (hardware path) - shed load
			// gracefully. hls.js retries a 503 on a fragment fetch, so playback
			// resumes once a slot frees instead of melting the CPU.
			slog.WarnContext(r.Context(), "hls-vod: at capacity, shedding segment",
				slog.String("media_id", mediaID),
				slog.Int("seg", segmentIdx))
			writeTooManyStreams(w, 2, "server at transcode session capacity")
			return
		}
		if errors.Is(err, apptranscoding.ErrVideoCapacityExhausted) {
			// Before blaming other viewers, be certain this request truly needs a
			// video encode. A source that only lacks its keyframe index would be
			// served by the zero-cost copy rung (never a capacity slot) the moment
			// the index lands: nudge the on-demand walk and say so, instead of
			// telling this viewer the host is full because of everyone else.
			if copyBlockedOnlyByMissingIndex(rp.Decision, streams) {
				if h.keyframeWarmer != nil {
					go h.keyframeWarmer(context.WithoutCancel(r.Context()), mediaID, sourcePathOf(item))
				}
				slog.Info("hls-vod: shedding a copy-eligible source whose index is still building",
					slog.String("media_id", mediaID), slog.Int("seg", segmentIdx))
				writeShed(w, ErrCodeFileNotReady, 10, "source keyframe index still being built; the copy rung needs no encode slot")
				return
			}
			// Host at its calibrated/admin-capped video-encode session limit -
			// shed load gracefully rather than starting a session that would
			// starve the ones already running on a weak NAS. A longer
			// Retry-After than the raw capacity cap above: a video encode slot
			// frees far less often than a rafale slot.
			slog.WarnContext(r.Context(), "hls-vod: at video transcoding capacity, shedding segment",
				slog.String("media_id", mediaID),
				slog.Int("seg", segmentIdx))
			h.forgetRefused(rp)
			writeTooManyStreams(w, 5, "server at video transcoding capacity")
			return
		}
		slog.WarnContext(r.Context(), "hls-vod: ensure failed",
			slog.String("media_id", mediaID),
			slog.Int("variant", variantIdx),
			slog.Int("seg", segmentIdx),
			slog.Bool("init", isInit),
			slog.Any("err", err))
		http.Error(w, `{"message":"transcode unavailable"}`, http.StatusServiceUnavailable)
		return
	}

	// The wait budget is producer-specific: the hardware orchestrator bursts
	// ahead and lands segment 0 fast (~25 s worst case), while the single paced
	// software encoder is slower and the client is expected to wait (~60 s).
	waitBudget := producer.WaitBudget()
	waitCtx, cancel := context.WithTimeout(r.Context(), waitBudget)
	defer cancel()
	if err := h.cache.Wait(waitCtx, key, fp.UseFMP4, waitBudget); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "segment wait timeout")
		slog.WarnContext(r.Context(), "hls-vod: segment timeout",
			slog.String("media_id", mediaID),
			slog.Int("variant", variantIdx),
			slog.Int("seg", segmentIdx),
			slog.Bool("init", isInit),
			slog.Any("err", err))
		http.Error(w, `{"message":"segment not yet ready, retry"}`, http.StatusServiceUnavailable)
		return
	}

	// Mark the hash as freshly accessed so the LRU sweeper keeps it warm. Reads
	// never bump file mtime, and the copy rung's ReadRate=0 mux freezes mtime
	// once it finishes - without this an actively-watched title would be evicted
	// out from under the player (re-mux storm). Cheap: one map write per segment.
	h.cache.Touch(key.DecisionHash)

	path := h.cache.Path(key, fp.UseFMP4)
	fi, statErr := os.Stat(path)
	if statErr != nil {
		span.RecordError(statErr)
		span.SetStatus(codes.Error, "segment missing")
		http.Error(w, `{"message":"segment missing"}`, http.StatusNotFound)
		return
	}
	// P3 ceiling-hit signal: a cost-modelled rung whose real segment ships at
	// or above its advertised bitrate is evidence the model under-priced this
	// title. Record it (in memory, O(1), off any probe) for the background
	// worker; never act on it here. An init segment or the copy rung carry no
	// model price, so they never signal.
	//
	// The measured segKbps is derived from the file SIZE, which on the default
	// path muxes audio next to the video and carries container overhead - while
	// VideoBitrate is the VIDEO ceiling alone. A video comfortably inside its
	// ceiling plus 192/384 kb/s of AAC would otherwise read as a ceiling hit on
	// the small rungs. Compare against the video ceiling PLUS the rung's muxed
	// audio, lifted by a small container margin so the mux overhead itself does
	// not trip it. A true hit (video pinned at maxrate) still clears this: the
	// segment then ships at VideoBitrate + audio + overhead.
	if !isInit && h.probeSignals != nil && variantIdx >= 0 && variantIdx < len(fp.Profiles) {
		if p := fp.Profiles[variantIdx]; p.CostModelled && !p.Copy && p.VideoBitrate > 0 {
			segKbps := float64(fi.Size()) * 8 / fp.Grid.SegmentSeconds() / 1000
			ceiling := float64(p.VideoBitrate+p.AudioBitrate) * ceilingHitContainerMargin
			if segKbps >= ceiling {
				h.probeSignals.RecordCeilingHit(mediaID)
			}
		}
	}

	h.stampLadderSegment(r, mediaID, rp, streams, variantIdx, isInit)

	setCORSHeaders(w, r, "")
	// Precise serving path per rung: the fingerprint knows whether this
	// variant's bytes are a video copy (remux) or an encode.
	servedBy := "transcode"
	if variantIdx >= 0 && variantIdx < len(fp.Profiles) && fp.Profiles[variantIdx].Copy {
		servedBy = "ffmpeg-copy"
	}
	w.Header().Set("X-Evey-Served-By", servedBy)
	if !isInit {
		if d, ok := h.firstSegment.take(startHintKey(r, mediaID), time.Now()); ok {
			metrics.HLSFirstSegmentSeconds.WithLabelValues(servedBy).Observe(d.Seconds())
		}
	}
	switch filepath.Ext(path) {
	case ".ts":
		w.Header().Set("Content-Type", "video/mp2t")
	case ".m4s", ".mp4":
		w.Header().Set("Content-Type", "video/mp4")
	}
	w.Header().Set("Cache-Control", "no-cache")
	serveSegmentFile(w, r, path)
}

// stampLadderSegment declares what a ladder segment (or init) carries: the
// video of rung variantIdx, by ffmpeg, copied when the rung the producer ran
// is the copy rung, else encoded on the route's backend; the muxed audio of
// the fingerprint's track, copied when the fingerprint says so. The init the
// segment decodes with tells whether the rung carries audio at all (a
// video-only rung beside an audio rendition does not).
func (h *hlsVODServe) stampLadderSegment(r *http.Request, mediaID string, rp *requestPlan, streams []*domainlibrary.MediaStream, variantIdx int, isInit bool) {
	st := deliveryStampOf(r)
	if st == nil || rp == nil || variantIdx < 0 || variantIdx >= len(rp.FP.Profiles) {
		return
	}
	copyRung := rp.FP.Profiles[variantIdx].Copy
	backend := ""
	if !copyRung {
		backend = videoBackendLabel(rp.Plan.HWAccel)
	}
	st.stampVideo(mediaID, domainplayback.EngineFFmpeg, copyRung, backend, sourceVideoCodec(streams))
	st.stampAudio(mediaID, domainplayback.EngineFFmpeg, rp.FP.AudioCopy, rp.AudioTrack, sourceAudioCodec(streams, rp.AudioTrack), false)
	key := "ffmpeg:" + rp.FPHash + ":" + strconv.Itoa(variantIdx)
	if isInit {
		st.stampInit(key)
		return
	}
	initPath := h.cache.Path(apptranscoding.SegmentKey{DecisionHash: rp.FPHash, VariantIdx: variantIdx, IsInit: true}, rp.FP.UseFMP4)
	st.stampMedia(key, func(context.Context) ([]byte, error) { return os.ReadFile(initPath) })
}

// producerForRequest resolves the StreamProducer (software vs hardware) for the
// current request. Wrapper for the call sites without a resolved plan (prewarm
// of the NEXT episode, tests): it recomputes the decision the same way the
// manifest/fingerprint path does, then delegates to producerForPlan.
func (h *hlsVODServe) producerForRequest(ctx context.Context, r *http.Request, streams []*domainlibrary.MediaStream, item *domainlibrary.MediaItem) apptranscoding.StreamProducer {
	if h.selector == nil {
		if h.orchestrator != nil {
			return h.orchestrator
		}
		return nil
	}
	rp, err := h.probePlan(r, itemID(item), item, streams)
	if err != nil {
		slog.WarnContext(ctx, "hls-vod: producer pick: plan resolution failed", slog.String("media_id", itemID(item)), slog.Any("err", err))
		return nil
	}
	return h.producerForPlan(rp)
}

// producerForPlan picks the producer for a resolved plan: a projection of
// plan.Route (ADR-0030), nothing is re-derived here.
func (h *hlsVODServe) producerForPlan(rp *requestPlan) apptranscoding.StreamProducer {
	// Every wired engine, whatever the gates say now: the plan already chose
	// its route, and a copy route opened by its playback's master must still
	// find the copy producer after the admin switched the rung off.
	return h.planResolverWith(h.copyProducer != nil, h.onDemand != nil).ProducerForPlan(rp.Plan)
}

// planAsServed is the plan an ffmpeg manifest serves. A copy the decision
// judged possible but whose copy rung is closed (a variable frame rate, a
// missing keyframe index) is served as a re-encode, and the manifest's URIs
// pin vd=transcode: the manifest is resolved under that pin too, or it seals
// the copy's fingerprint, every variant re-derives the transcode's, and each
// one is refused 410 - a master the player refetched forever.
func (h *hlsVODServe) planAsServed(r *http.Request, mediaID string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan) (*http.Request, *requestPlan) {
	if rp.IsCopy || rp.Decision.VideoDecision != "copy" || r.URL.Query().Get("vd") != "" {
		return r, rp
	}
	pinned := r.Clone(r.Context())
	q := pinned.URL.Query()
	q.Set("vd", "transcode")
	pinned.URL.RawQuery = q.Encode()
	// The request already marshalled (profile prefs, track, streams), with the
	// pin a variant request reads off its URI.
	req := rp.Request
	req.PinnedVideoDecision = "transcode"
	plan, err := h.planResolverFor(r).Resolve(r.Context(), req)
	if err != nil {
		return r, rp
	}
	// The pin resolves the transcode ladder unjudged (a child URL resolves
	// ONE plan), so the fit the first resolution found for the receiver's
	// line or floor rides along: same ladder, same rung index. Without it the
	// rescue reload on a title whose copy rung is closed was served the whole
	// ladder again - the symptom the fit exists to end.
	// The pinned ladder is frozen under its own admission pin key: the fit's
	// index only names the same rung on a ladder of the same shape.
	if fit := rp.Plan.Fit; fit.Single && !plan.Fit.Single && fit.Rung >= 0 && fit.Rung < len(plan.Ladder) && len(plan.Ladder) == len(rp.Plan.Ladder) {
		plan.Fit = fit
		plan.Decision.TranscodeReasons = append(plan.Decision.TranscodeReasons, rp.Plan.FitReasons()...)
		slog.InfoContext(r.Context(), "hls-vod: fit carried onto the plan as served",
			slog.String("media_id", mediaID), slog.String("rung", plan.Ladder[fit.Rung].Name),
			slog.Any("reasons", rp.Plan.FitReasons()), slog.String("fp", plan.FingerprintHash))
	}
	return pinned, &requestPlan{
		Plan:       plan,
		Decision:   plan.Decision,
		Profiles:   plan.Ladder,
		AudioTrack: rp.AudioTrack,
		FP:         plan.Fingerprint,
		FPHash:     plan.FingerprintHash,
		IsCopy:     plan.Route.Copy,
		Request:    req,
	}
}

// segmentAtFor turns a position into a segment of THIS plan: a copy rung
// indexes its keyframe plan, every other rung its grid.
func (h *hlsVODServe) segmentAtFor(ctx context.Context, rp *requestPlan, mediaID string) func(sec float64) int {
	if rp.IsCopy {
		if planner, ok := h.copyProducer.(interface {
			CopyPlan(context.Context, string) ([]apptranscoding.CopySegment, error)
		}); ok {
			if plan, err := planner.CopyPlan(ctx, mediaID); err == nil && len(plan) > 0 {
				return func(sec float64) int { return copySegmentAt(plan, sec) }
			}
		}
	}
	return rp.FP.Grid.SegmentIndexAt
}

// isCopyRequest - the copy-rung routing moved to the app layer
// (PlanResolver.IsCopy), a DECISION-level fact (no route behind it); a wrapper
// for the adapter's decision-only call sites and tests.
func (h *hlsVODServe) isCopyRequest(decision domaintranscoding.PlaybackDecision, streams []*domainlibrary.MediaStream, sourceBytes int64) bool {
	return h.planResolver().IsCopy(decision, streams, sourceBytes)
}

// durationMissingError is the specific 503 we return when a media file's
// duration isn't yet probed. The frontend retries on 503; a background re-probe
// is triggered by the library scheduler in the normal course.
//
// empty says the file holds no byte at all (a copy that never landed): no
// probe will ever give it a duration, so the viewer is told the file cannot
// be read instead of being asked to wait.
type durationMissingError struct {
	mediaID string
	empty   bool
}

func (e *durationMissingError) Error() string {
	return fmt.Sprintf("durationMissingError: media %s has no duration_ms", e.mediaID)
}

func (h *hlsVODServe) writeManifestErr(ctx context.Context, w http.ResponseWriter, span trace.Span, err error, mediaID string) {
	if dme, ok := errors.AsType[*durationMissingError](err); ok && dme != nil {
		span.SetStatus(codes.Error, "duration missing")
		slog.WarnContext(ctx, "hls-vod: duration missing",
			slog.String("media_id", mediaID))
		// A bare 503 reads as "too many streams" on every client: name the
		// real reason.
		if dme.empty {
			writeShed(w, ErrCodeFileUnreadable, 3600, "media file is empty")
			return
		}
		writeShed(w, ErrCodeFileNotReady, 5, "media duration not yet probed, retry")
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, "buildManifestInput")
	// span.RecordError is a no-op unless OTLP tracing is configured, which is
	// not the default on a self-hosted NAS - without this line, the single
	// most-hit read path failed with zero server-side trace of why.
	slog.ErrorContext(ctx, "hls-vod: manifest build failed",
		slog.String("media_id", mediaID), slog.Any("err", err))
	http.Error(w, `{"message":"manifest error"}`, http.StatusInternalServerError)
}

// ---- small parsing helpers (kept private to this file) ----

func parseIntQuery(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func splitCSVQuery(r *http.Request, key string) []string {
	if v := r.URL.Query().Get(key); v != "" {
		return strings.Split(v, ",")
	}
	return nil
}

// servePrewarmNext handles POST /api/v1/media/{id}/prewarm-next. The {id}
// is the *current* episode. The handler resolves the next episode in the
// series and spawns a ffmpeg rafale targeting its first segment so a
// later autoplay (or next-ep button) hits a warm cache and starts in
// under a second. Safe to fire multiple times - EnsureSegmentRange is
// idempotent.
//
// Returns 200 + {next_media_item_id} on success, 204 when the current
// episode is the series finale, 4xx on bad input. Never propagates a
// transcode error to the player; warm-up failure is a UX nicety, not a
// hard playback path.
func (h *hlsVODServe) servePrewarmNext(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracing.StartSpan(r.Context(), "http.transcode.PrewarmNext")
	defer span.End()
	r = r.WithContext(ctx)
	// The next episode's master will read the packaging switches as they are
	// now: warm the plan it will resolve.
	r = h.stampServingGates(r)

	currentID := r.PathValue("id")
	if currentID == "" {
		http.Error(w, `{"message":"missing media id"}`, http.StatusBadRequest)
		return
	}

	claims := HTTPClaimsFromContext(r.Context())
	curItem, err := h.libSvc.GetMediaItem(r.Context(), currentID)
	if err != nil || curItem == nil {
		http.Error(w, `{"message":"current media not found"}`, http.StatusNotFound)
		return
	}
	if !checkLibraryAccess(r.Context(), w, claims, curItem.LibraryID, h.libraryAccess) {
		return
	}
	// Parental on the CURRENT episode too (this route is behind `auth` with the
	// real ProfileID, so it IS evaluable): a kid blocked on the current title
	// must not use prewarm-next as a pivot to discover/prefetch the next one.
	if !checkParental(r.Context(), w, claims, curItem, h.parental) {
		return
	}
	if curItem.Type != "episode" {
		// Only series episodes have a "next ep". For movies, no-op.
		w.WriteHeader(http.StatusNoContent)
		return
	}

	nextItem, err := h.libSvc.NextEpisodeOf(r.Context(), currentID)
	if err != nil {
		span.RecordError(err)
		slog.WarnContext(r.Context(), "prewarm: next episode lookup failed", slog.String("current_id", currentID), slog.Any("err", err))
		http.Error(w, `{"message":"prewarm lookup failed"}`, http.StatusInternalServerError)
		return
	}
	if nextItem == nil || nextItem.File == nil || nextItem.File.Path == "" {
		// Series finale or next ep file missing - nothing to warm.
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Re-check access on the NEXT item independently. The current item's
	// access doesn't imply the next one - a series can straddle libraries,
	// and a kid profile may have access to the current ep but not the next
	// (different rating / blocked tags). Without these two checks an
	// attacker could pivot from an accessible ep to trigger a transcode
	// rafale on any media they shouldn't see.
	if !checkLibraryAccess(r.Context(), w, claims, nextItem.LibraryID, h.libraryAccess) {
		return
	}
	if !checkParental(r.Context(), w, claims, nextItem, h.parental) {
		return
	}

	streams, err := h.libSvc.GetMediaStreams(r.Context(), string(nextItem.ID))
	if err != nil {
		span.RecordError(err)
		slog.WarnContext(r.Context(), "prewarm: streams lookup failed", slog.String("next_id", string(nextItem.ID)), slog.Any("err", err))
		http.Error(w, `{"message":"prewarm streams lookup failed"}`, http.StatusInternalServerError)
		return
	}

	// Build the same fingerprint the player would generate when it starts
	// playing this next episode: capabilities forwarded via query params,
	// per-title ladder via the plan, defaults safe.
	// Use the SAME builder the player path uses, so the warmed segments hash
	// identically to what the player will request (it earlier drifted -
	// HDRTonemap/ForceSidecarSubs hardcoded - so HDR/sidecar prewarms missed the
	// cache). One source of truth now also carries HWTonemap.
	rp, err := h.probePlan(r, string(nextItem.ID), nextItem, streams)
	if err != nil {
		slog.WarnContext(r.Context(), "prewarm: fingerprint build failed", slog.String("next_id", string(nextItem.ID)), slog.Any("err", err))
		http.Error(w, `{"message":"prewarm fingerprint failed"}`, http.StatusInternalServerError)
		return
	}
	// A client that plays the next episode's file as it is never asks for a
	// segment, and one the packager serves reads them straight off the file,
	// with no process to start: warming either spends a remux or an encode on
	// a cache nobody reads.
	if reason := h.prewarmNotNeeded(r, nextItem, streams, rp); reason != "" {
		slog.Info("prewarm: skipped, "+reason,
			slog.String("current_id", currentID),
			slog.String("next_id", string(nextItem.ID)))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `{"next_media_item_id":%q}`+"\n", string(nextItem.ID))
		return
	}
	fp := rp.FP

	// Route the warm-up through the SAME producer the player will use for this
	// next episode (software vs hardware) so the warmed segments land in the
	// cache bucket the player reads. Resolved from the next item (container +
	// source size for the copy-rung disk guard).
	producer := h.producerForRequest(r.Context(), r, streams, nextItem)
	if producer == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `{"next_media_item_id":%q}`+"\n", string(nextItem.ID))
		return
	}
	if err := producer.EnsureSegmentRange(r.Context(), fp, prewarmStartVariant(r, rp.Profiles), 0); err != nil {
		// Don't fail the response - the player will reach a cold cache
		// on switch, just no faster than before.
		if errors.Is(err, apptranscoding.ErrVideoCapacityExhausted) {
			// Expected graceful degradation under load, not a bug: the host is at
			// its video-encode session cap, so the best-effort prewarm backs off
			// instead of starving an in-flight viewer's encoder.
			slog.Info("prewarm: skipped, host at video transcoding capacity",
				slog.String("next_id", string(nextItem.ID)))
		} else {
			slog.WarnContext(r.Context(), "prewarm: producer EnsureSegmentRange failed",
				slog.String("next_id", string(nextItem.ID)), slog.Any("err", err))
		}
	} else {
		slog.Info("prewarm: rafale spawned for next episode",
			slog.String("current_id", currentID),
			slog.String("next_id", string(nextItem.ID)),
			slog.String("next_title", nextItem.Title))
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `{"next_media_item_id":%q}`+"\n", string(nextItem.ID))
}

// prewarmNotNeeded says why a plan has no segment worth making ready ahead of
// its playback, or "" when it has.
func (h *hlsVODServe) prewarmNotNeeded(r *http.Request, next *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan) string {
	switch {
	case rp.Decision.PlayMethod == "direct_play":
		return "the next episode plays as a file"
	case rp.Plan.Delivery.Video == apptranscoding.EngineMkvgo && h.packagerBuilds(r, next, streams, rp):
		return "the packager serves the next episode off the file"
	}
	return ""
}

// packagerBuilds reports whether the packager can serve the plan that names
// it. A file it cannot read (a transport stream) is served by ffmpeg for the
// same plan, and that one has a first segment to make ready. Building the
// plan here also readies it for the playback to come.
func (h *hlsVODServe) packagerBuilds(r *http.Request, next *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan) bool {
	if h.onDemand == nil {
		return false
	}
	_, err := h.buildPlan(r, string(next.ID), next, streams, rp)
	return err == nil
}

// prewarmStartVariant is the rung the client will open the next episode on.
// A player that pins the top of the ladder (the web player, on Auto) says so
// with ?startRung=top. One that carries its rung from an episode to the next
// (the phone's, which keeps its measure of the network) names the height it
// is playing with ?startHeight: the highest rung no taller than it. Warming
// rung 0 for either readied the lowest picture while the first segment it
// asked for was still to encode. Any other client keeps rung 0, the only rung
// of a copy.
func prewarmStartVariant(r *http.Request, profiles []domaintranscoding.HLSProfile) int {
	q := r.URL.Query()
	if q.Get("startRung") == "top" && len(profiles) > 1 {
		return len(profiles) - 1
	}
	playing, err := strconv.Atoi(q.Get("startHeight"))
	if err != nil {
		return 0
	}
	start := 0
	for i, p := range profiles {
		if p.Height <= playing && p.Height >= profiles[start].Height {
			start = i
		}
	}
	return start
}

// serveManifestMPD serves manifest.mpd for the plan this request resolves.
// A presentation the packager carries (Delivery.Video == mkvgo) gets the
// packager's own manifest, as before. Any other - a transcode ladder, the
// ffmpeg copy fallback - gets the manifest declared from the plan over the
// very fragments the HLS playlists address (ManifestGenerator.MPD): same
// auth suffix, same fragments, nothing produced or read for it. A
// presentation whose timeline cannot be declared exactly (legacy clock grid)
// answers 404: HLS stays the default everywhere, DASH is offered on top of
// it when it can be honest.
func (h *hlsVODServe) serveManifestMPD(w http.ResponseWriter, r *http.Request, mediaID string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, span trace.Span) {
	rp, err := h.probePlan(r, mediaID, item, streams)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}
	fallback := ""
	if rp.Plan.Delivery.Video == apptranscoding.EngineMkvgo {
		// The packager's own manifest, from the plan this one resolution
		// decided (built once, served as is: no second resolution). One it
		// cannot build (an MPEG-TS: mkvgo reads no transport stream) is served
		// by the ffmpeg path for the same plan, as its HLS master is.
		fallback = fallbackPackagerUnwired
		if h.onDemand != nil {
			plan, perr := h.buildPlan(r, mediaID, item, streams, rp)
			if viewerLeft(r, perr) {
				return
			}
			if perr == nil {
				if (rp.Plan.Delivery.Audio == apptranscoding.EngineFFmpeg || rp.Plan.Delivery.AudioPerTrack) && h.audio != nil {
					// Hybrid: the packager's video beside Evey's renditions.
					h.serveHybridMPD(w, r, mediaID, item, streams, rp, plan, span)
					return
				}
				if rp.Plan.Delivery.Audio != apptranscoding.EngineMkvgo {
					// The client's own decoder (wasm): no rendition to declare.
					// HLS serves it.
					slog.InfoContext(r.Context(), "hls-vod: dash manifest not offered, the plan's audio is not the packager's",
						slog.String("media_id", mediaID), slog.String("audio_engine", string(rp.Plan.Delivery.Audio)))
					http.Error(w, `{"message":"dash is not available for this presentation"}`, http.StatusNotFound)
					return
				}
				h.checkDelivery(r, mediaID, rp, apptranscoding.DeliveryPath{VideoCopy: true, VideoEngine: apptranscoding.EngineMkvgo, AudioEngine: apptranscoding.EngineMkvgo}, "")
				h.servePlanResourceData(w, r, mediaID, plan, planKeep(rp, streams), "manifest.mpd", span)
				return
			}
			slog.WarnContext(r.Context(), "hls-vod: dash manifest: on-demand plan build failed, the ffmpeg path serves this plan",
				slog.String("media_id", mediaID), slog.Any("err", perr))
			fallback = fallbackPackagerUnbuildable
		}
	}
	if !checkPlayable(w, item) {
		// Block-ordered: only the packager's own manifest is served.
		span.SetStatus(codes.Error, "file needs remux")
		return
	}
	// Serving binds this token to the plan's hash and reclaims the one it
	// left, and says what it served, exactly as the HLS master does: the
	// manifest is declared from the plan AS SERVED, so every segment URI it
	// emits names the fingerprint the segment request resolves. Declared
	// from the plan before the pin, a title whose copy rung is closed sealed
	// the copy's fingerprint and every segment was refused as stale.
	r, rp = h.planAsServed(r, mediaID, item, streams, rp)
	h.reclaimSupersededHash(r, mediaID, rp)
	in, err := h.buildManifestInputWith(r, mediaID, item, streams, rp)
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}
	if planner, ok := h.copyProducer.(interface {
		CopyPlan(context.Context, string) ([]apptranscoding.CopySegment, error)
	}); ok && rp.IsCopy {
		segs, perr := planner.CopyPlan(r.Context(), mediaID)
		if perr != nil {
			slog.WarnContext(r.Context(), "hls-vod: dash manifest: copy plan unavailable",
				slog.String("media_id", mediaID), slog.Any("err", perr))
		}
		in.CopySegments = segs
		// The copy rung's bits are the source's (its fingerprint carries a
		// placeholder), as the HLS copy master advertises them.
		if len(in.Profiles) == 1 {
			in.Profiles = slices.Clone(in.Profiles) // the plan's own ladder stays untouched
			in.Profiles[0].VideoBitrate = copyPeakKbpsOf(item)
		}
	}
	mpd, err := h.manifestGen.MPD(in)
	if errors.Is(err, apptranscoding.ErrDASHUnavailable) {
		span.SetStatus(codes.Error, "dash unavailable")
		slog.InfoContext(r.Context(), "hls-vod: dash manifest not offered, no exact timeline for this presentation",
			slog.String("media_id", mediaID), slog.String("grid", rp.FP.Grid.String()))
		http.Error(w, `{"message":"dash is not available for this presentation"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		h.writeManifestErr(r.Context(), w, span, err, mediaID)
		return
	}
	h.checkDelivery(r, mediaID, rp, apptranscoding.DeliveryPath{VideoCopy: rp.IsCopy, VideoEngine: apptranscoding.EngineFFmpeg, AudioEngine: apptranscoding.EngineFFmpeg}, fallback)
	if !rp.IsCopy {
		cause := apptranscoding.TranscodeCause(rp.Decision, streams)
		metrics.HLSVODTranscodeSessions.WithLabelValues(cause).Inc()
		slog.InfoContext(r.Context(), "hls-vod: transcode dash manifest served",
			slog.String("media_id", mediaID),
			slog.String("cause", cause),
			slog.String("reasons", strings.Join(rp.Decision.TranscodeReasons, ",")),
			slog.String("video_codec", rp.Plan.VideoCodec),
			slog.String("hw_accel", rp.Plan.HWAccel))
	}
	setCORSHeaders(w, r, "")
	w.Header().Set("X-Evey-Served-By", "ffmpeg")
	w.Header().Set("Content-Type", "application/dash+xml")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(mpd))
	slog.InfoContext(r.Context(), "hls-vod: dash manifest served",
		slog.String("media_id", mediaID),
		slog.Int("profiles", len(in.Profiles)),
		slog.Bool("copy", rp.IsCopy),
		slog.String("grid", rp.FP.Grid.String()))
}

// blockOrderedServable names what a block-ordered file may be asked for: the
// entry points (which refuse any plan the packager does not carry whole) and
// the packager's own resources.
func blockOrderedServable(file string) bool {
	return file == "master.m3u8" || file == "manifest.mpd" || file == "key" || file == "bitrate-test" ||
		strings.HasPrefix(file, onDemandPrefix)
}

// packagerCarriesWhole: a file that needs no re-mux, or a plan whose video
// and audio are both the packager's - the one reader a block-ordered file
// plays through.
func packagerCarriesWhole(item *domainlibrary.MediaItem, rp *requestPlan) bool {
	return !item.File.NeedsRemux() ||
		(rp.Plan.Delivery.Video == apptranscoding.EngineMkvgo && rp.Plan.Delivery.Audio == apptranscoding.EngineMkvgo && !rp.Plan.Delivery.AudioPerTrack)
}
