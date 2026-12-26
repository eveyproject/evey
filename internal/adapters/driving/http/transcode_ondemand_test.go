package httpapi

// Tests for the on-demand HLS/DASH copy rung (mp4.PlanHLS) routing: the
// eligibility gate (video+audio copy, all audio tracks CMAF-carriable) and the
// serve path (master + prefixed sub-resource), plus the fail-soft fallback to
// the ffmpeg pipeline when the source can't be packaged.

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/pkg/metrics"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
)

// --- fakes ---

type fakeOnDemandPlan struct {
	resources map[string][]byte
	dash      bool
	sourceID  string
	// refuse makes every Resource fail with ErrSourceChanged, as a plan whose
	// file was replaced under it.
	refuse bool
	// videoCodec is the RFC 6381 string the plan read in its video sample
	// entry ("" = it names none).
	videoCodec string
	// audioCodecs is the RFC 6381 string of each audio track the plan
	// packages, by the file's track number.
	audioCodecs map[int]string
	// supplemental is the SUPPLEMENTAL-CODECS value of the plan's master
	// ("" = it serves no Dolby Vision).
	supplemental string
	// profile81 marks a plan built with the profile 8.1 conversion.
	profile81 bool
}

func (p *fakeOnDemandPlan) VideoSupplementalCodecs() string { return p.supplemental }
func (p *fakeOnDemandPlan) DolbyVisionProfile81() bool      { return p.profile81 }

func (p *fakeOnDemandPlan) Resource(_ context.Context, name string) ([]byte, string, error) {
	if p.refuse {
		return nil, "", fmt.Errorf("fake: %w", apptranscoding.ErrSourceChanged)
	}
	if d, ok := p.resources[name]; ok {
		return d, "application/vnd.apple.mpegurl", nil
	}
	return nil, "", fmt.Errorf("fake: no resource %q: %w", name, apptranscoding.ErrNoResource)
}
func (p *fakeOnDemandPlan) Resources() []string { return []string{"master.m3u8"} }
func (p *fakeOnDemandPlan) NumSegments() int    { return 1 }
func (p *fakeOnDemandPlan) HasDASH() bool       { return p.dash }
func (p *fakeOnDemandPlan) SourceID() string    { return p.sourceID }
func (p *fakeOnDemandPlan) VideoCodec() string  { return p.videoCodec }
func (p *fakeOnDemandPlan) AudioCodec(fileTrackID int) string {
	return p.audioCodecs[fileTrackID]
}

type fakeOnDemandPackager struct {
	plan     *fakeOnDemandPlan
	err      error
	calls    int
	lastOpts apptranscoding.OnDemandOptions
	// replanned is what Replan returns (the plan of the replaced file).
	replanned *fakeOnDemandPlan
	replans   int
}

func (p *fakeOnDemandPackager) Replan(_ context.Context, _ apptranscoding.OnDemandPlan) (apptranscoding.OnDemandPlan, error) {
	p.replans++
	if p.replanned == nil {
		return nil, fmt.Errorf("fake: no replanned plan")
	}
	p.plan = p.replanned
	return p.replanned, nil
}

func (p *fakeOnDemandPackager) Plan(_ context.Context, _ string, opts apptranscoding.OnDemandOptions) (apptranscoding.OnDemandPlan, error) {
	p.calls++
	p.lastOpts = opts
	if p.err != nil {
		return nil, p.err
	}
	return p.plan, nil
}

// copyEligibleAV is one H.264 video + one AAC audio track - the source the
// on-demand rung packages verbatim (video copy + all-audio-carriable).
func copyEligibleAV() []*domainlibrary.MediaStream {
	w, hgt, level := 1920, 1080, 40
	ch := 2
	return []*domainlibrary.MediaStream{
		{
			StreamType: domainlibrary.StreamTypeVideo,
			Codec:      "h264",
			Profile:    "High",
			Width:      &w,
			Height:     &hgt,
			Level:      &level,
			Keyframes:  []int64{0, 6000, 12000},
		},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Channels: &ch, IsDefault: true},
	}
}

func onDemandItem() *domainlibrary.MediaItem {
	return &domainlibrary.MediaItem{
		File: &domainlibrary.MediaFile{Path: "/media/movie.mkv", Size: 1 << 20},
	}
}

func onDemandReq() *http.Request {
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4", nil)
	return req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
}

// --- eligibility ---

// planFor is the request's plan as serveMaster resolves it: the strategy the
// packager master EXECUTES (it decides nothing itself).
func planFor(t *testing.T, h *hlsVODServe, r *http.Request, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream) *requestPlan {
	t.Helper()
	rp, err := h.probePlan(r, "m1", item, streams)
	require.NoError(t, err)
	return rp
}

// The delivery strategy is the PLAN's (resolveDelivery): the handler reads it
// off its own resolution, with its wiring (packager, audio pipeline) as facts.
func TestHandlerPlan_DeliveryStrategy(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}

	d := planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()).Plan.Delivery
	assert.Equal(t, apptranscoding.DeliveryStrategy{Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineMkvgo}, d, "h264 copy + aac: the packager's presentation")

	dts := copyEligibleAV()
	dts[1].Codec = "dts"
	d = planFor(t, h, onDemandReq(), onDemandItem(), dts).Plan.Delivery
	assert.Equal(t, apptranscoding.DeliveryStrategy{Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineFFmpeg, AudioPerTrack: true}, d, "a non-carriable track (dts): the hybrid master")

	noKF := copyEligibleAV()
	noKF[0].Keyframes = nil
	d = planFor(t, h, onDemandReq(), onDemandItem(), noKF).Plan.Delivery
	assert.Equal(t, apptranscoding.EngineFFmpeg, d.Video, "no keyframe index: not a copy, ffmpeg")

	unwired := newCopyTestHandler(t)
	d = planFor(t, unwired, onDemandReq(), onDemandItem(), copyEligibleAV()).Plan.Delivery
	assert.Equal(t, apptranscoding.EngineFFmpeg, d.Video, "no packager wired: ffmpeg")
}

// --- serve ---

func TestTryServePlanMaster_ServesPlan(t *testing.T) {
	h := newCopyTestHandler(t)
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{
		resources: map[string][]byte{"master.m3u8": []byte("#EXTM3U\nod_playlist.m3u8\n")},
	}}
	h.onDemand = pkg

	w := httptest.NewRecorder()
	served, _ := h.servePackagerMaster(w, onDemandReq(), "m1", onDemandItem(), copyEligibleAV(), planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()), noopSpan())
	assert.True(t, served, "eligible + plan built → served from the packager")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "od_playlist.m3u8")
	assert.Equal(t, 1, pkg.calls)
}

// The wiring that closes the blind spot: serving from the packager must make
// the media count as active playback. Without it the anti-starvation guards see
// an idle server (no ffmpeg session exists on this path) and let background
// workers compete with the viewer for the same disk.
func TestServePlanResource_MarksPlaybackActive(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{
		resources: map[string][]byte{"master.m3u8": []byte("#EXTM3U\n")},
	}}
	act := apptranscoding.NewPlaybackActivity(time.Minute)
	h.playbackActivity = act

	assert.Equal(t, 0, act.ActiveSessionCount(), "nothing served yet")

	served, _ := h.servePackagerMaster(httptest.NewRecorder(), onDemandReq(), "m1", onDemandItem(), copyEligibleAV(), planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()), noopSpan())

	assert.True(t, served)
	assert.Equal(t, 1, act.ActiveSessionCount(), "an mkvgo-served playback must register as active")
}

// A fallthrough to ffmpeg must NOT register on-demand activity: that playback
// spawns a real session, which the producer counters already see. Counting it
// here too would double it.
func TestServePlanResource_NoActivityOnFallthrough(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("no Cues index")}
	act := apptranscoding.NewPlaybackActivity(time.Minute)
	h.playbackActivity = act

	served, _ := h.servePackagerMaster(httptest.NewRecorder(), onDemandReq(), "m1", onDemandItem(), copyEligibleAV(), planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()), noopSpan())

	assert.False(t, served)
	assert.Equal(t, 0, act.ActiveSessionCount(), "a plan that never served must not count as playback")
}

func TestTryServePlanMaster_FallsBackOnBuildError(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("no Cues index")}

	w := httptest.NewRecorder()
	served, _ := h.servePackagerMaster(w, onDemandReq(), "m1", onDemandItem(), copyEligibleAV(), planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()), noopSpan())
	assert.False(t, served, "a plan-build error falls through to the ffmpeg master (no response written)")
	assert.Equal(t, http.StatusOK, w.Code, "nothing written yet")
	assert.Empty(t, w.Body.String())
}

func TestBuildHybridMaster(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts" // audio must be re-encoded → hybrid master

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	assert.Contains(t, master, "od_playlist.m3u8", "video variant points at the packager")
	assert.Contains(t, master, "#EXT-X-MEDIA:TYPE=AUDIO", "Evey audio rendition group present")
	assert.Contains(t, master, "mp4a.40.2", "audio advertised as AAC (re-encoded), not dts")
	assert.NotContains(t, master, "stream_0.m3u8", "video is NOT served by the ffmpeg pipeline")
}

// The wasm-audio master must name the mkvgo audio rendition CORRECTLY: without
// track-trim the k-th audio track is audio{k+1}; with trim the plan keeps only
// the resolved track and renumbers it to audio1. And ?audioTrack must ride the
// URI so the sub-resource rebuilds the same trimmed plan. Guards the review's
// HIGH finding (wrong index → 404 → silent fallback; missing param → wrong lang).
func TestBuildWasmAudioMaster_AudioRenditionURI(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000}}
	ch := func(n int) *int { return &n }
	vw, vh, lvl := 1920, 1080, 40
	streams := []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "h264", Profile: "High", Width: &vw, Height: &vh, Level: &lvl, Keyframes: []int64{0, 6000, 12000}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: ch(6), IsDefault: true},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: ch(6)},
	}
	mkReq := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/master.m3u8?wasmAudio=1&audioTrack=1&videoCodecs=h264&audioCodecs=aac&containers=mp4", nil)
		return req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	}

	// Trim OFF: audioTrack=1 (2nd audio track) → the 2nd rendition, od_audio2.
	h.onDemandTrackTrim = false
	off, err := h.buildWasmAudioMaster(mkReq(), "m1", item, streams, planFor(t, h, mkReq(), item, streams), true, true, 1, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, off, `#EVEY-AUDIO-URI:"od_audio2.m3u8?audioTrack=1`, "untrimmed: k-th track is audio{k+1} and ?audioTrack rides along")

	// Trim ON: the plan keeps one track, renumbered to audio1, whatever the ordinal.
	h.onDemandTrackTrim = true
	on, err := h.buildWasmAudioMaster(mkReq(), "m1", item, streams, planFor(t, h, mkReq(), item, streams), true, true, 1, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, on, `#EVEY-AUDIO-URI:"od_audio1.m3u8?audioTrack=1`, "trimmed: the kept track is renumbered to audio1")
	assert.NotContains(t, on, "od_audio2.m3u8", "a trimmed plan has no audio2 to reference")
}

// The wasm-audio master must ALSO name the AAC rendition of the same track
// (#EVEY-AUDIO-AAC-URI) so the client can start with native decode while the
// wasm decoder boots (bi-source relay), and that URI must NOT carry wasmAudio=1
// (with it, the audio handler serves the AC-3 copy, not AAC). Only emitted when
// the audio-rendition feature is on - its handlers 404 otherwise.
func TestBuildWasmAudioMaster_AacRelayURI(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000}}
	ch := func(n int) *int { return &n }
	vw, vh, lvl := 1920, 1080, 40
	streams := []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "h264", Profile: "High", Width: &vw, Height: &vh, Level: &lvl, Keyframes: []int64{0, 6000, 12000}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: ch(6), IsDefault: true},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: ch(6)},
	}
	mkReq := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/master.m3u8?wasmAudio=1&audioTrack=1&videoCodecs=h264&audioCodecs=aac&containers=mp4", nil)
		return req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	}

	h.audioRenditionEnabled = true
	master, err := h.buildWasmAudioMaster(mkReq(), "m1", item, streams, planFor(t, h, mkReq(), item, streams), true, true, 1, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, master, `#EVEY-AUDIO-AAC-URI:"audio_1.m3u8?`, "relay tag names the AAC rendition of the SAME track")
	aacLine := ""
	for line := range strings.SplitSeq(master, "\n") {
		if strings.HasPrefix(line, "#EVEY-AUDIO-AAC-URI:") {
			aacLine = line
		}
	}
	assert.Contains(t, aacLine, "audioTrack=1", "decision params ride the AAC URI")
	assert.NotContains(t, aacLine, "wasmAudio", "wasmAudio=1 on the AAC URI would serve the AC-3 copy instead")

	// Feature off: the AAC handlers 404, so the tag must not be advertised.
	h.audioRenditionEnabled = false
	master, err = h.buildWasmAudioMaster(mkReq(), "m1", item, streams, planFor(t, h, mkReq(), item, streams), true, true, 1, nil, nil)
	require.NoError(t, err)
	assert.NotContains(t, master, "#EVEY-AUDIO-AAC-URI")
}

func TestServeOnDemandResource_Segment(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{
		resources: map[string][]byte{"seg00001.m4s": []byte("segbytes")},
	}}

	// The dispatcher strips the od_ prefix before Resource().
	w := httptest.NewRecorder()
	h.serveOnDemandResource(w, onDemandReq(), "m1", "od_seg00001.m4s", onDemandItem(), nil, noopSpan())
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "segbytes", w.Body.String())
}

func TestServeOnDemandResource_FeatureOff404(t *testing.T) {
	h := newCopyTestHandler(t) // onDemand nil
	w := httptest.NewRecorder()
	h.serveOnDemandResource(w, onDemandReq(), "m1", "od_seg00001.m4s", onDemandItem(), nil, noopSpan())
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestServeOnDemandResource_UnknownName404(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{resources: map[string][]byte{}}}
	w := httptest.NewRecorder()
	h.serveOnDemandResource(w, onDemandReq(), "m1", "od_bogus.m4s", onDemandItem(), nil, noopSpan())
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// --- AES-128 encryption ---

func TestDeriveHLSKey(t *testing.T) {
	h := &hlsVODServe{hlsAESSecret: []byte("0123456789abcdef0123456789abcdef")}
	k1 := h.deriveHLSKey("mi-1")
	assert.Len(t, k1, 16, "AES-128 key is 16 bytes")
	assert.Equal(t, k1, h.deriveHLSKey("mi-1"), "deterministic per media")
	assert.NotEqual(t, k1, h.deriveHLSKey("mi-2"), "different media → different key")
}

func TestServeHLSKey_DisabledIs404(t *testing.T) {
	h := &hlsVODServe{} // onDemandEncrypt false, no secret
	w := httptest.NewRecorder()
	h.serveHLSKey(w, onDemandReq(), "mi-1", noopSpan())
	assert.Equal(t, http.StatusNotFound, w.Code, "key endpoint 404s unless encryption is on")
}

func TestServeHLSKey_ServesKeyBytes(t *testing.T) {
	h := &hlsVODServe{onDemandEncrypt: true, hlsAESSecret: []byte("0123456789abcdef0123456789abcdef")}
	w := httptest.NewRecorder()
	h.serveHLSKey(w, onDemandReq(), "mi-1", noopSpan())
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, w.Body.Bytes(), 16, "serves the raw 16-byte key")
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"), "key must not be cached")
	assert.Equal(t, h.deriveHLSKey("mi-1"), w.Body.Bytes(), "serves this media's derived key")
}

// --- AES-128 key rotation (forward secrecy) ---

func TestDeriveHLSKeyN(t *testing.T) {
	h := &hlsVODServe{hlsAESSecret: []byte("0123456789abcdef0123456789abcdef")}
	k0 := h.deriveHLSKeyN("mi-1", 0)
	assert.Len(t, k0, 16)
	assert.Equal(t, k0, h.deriveHLSKeyN("mi-1", 0), "deterministic per (media, index)")
	assert.NotEqual(t, k0, h.deriveHLSKeyN("mi-1", 1), "different period → different key")
	assert.NotEqual(t, k0, h.deriveHLSKey("mi-1"), "rotated key differs from the single-key derivation")
}

func TestServeHLSKey_RotationIndex(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	h := &hlsVODServe{onDemandEncrypt: true, hlsAESSecret: secret, hlsKeyRotateSegments: 10}
	keyReq := func(q string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/hls/mi-1/key"+q, nil)
		w := httptest.NewRecorder()
		h.serveHLSKey(w, req, "mi-1", noopSpan())
		return w
	}

	w2 := keyReq("?i=2")
	assert.Equal(t, http.StatusOK, w2.Code)
	assert.Equal(t, h.deriveHLSKeyN("mi-1", 2), w2.Body.Bytes(), "serves the requested period's key")
	assert.NotEqual(t, h.deriveHLSKeyN("mi-1", 3), w2.Body.Bytes(), "period 2 != period 3")

	// No index → the single-key derivation (backward compatible).
	assert.Equal(t, h.deriveHLSKey("mi-1"), keyReq("").Body.Bytes())

	// Malformed / out-of-range indices are rejected, not silently derived.
	for _, bad := range []string{"?i=abc", "?i=-1", "?i=99999"} {
		assert.Equal(t, http.StatusBadRequest, keyReq(bad).Code, bad)
	}
}

func TestBuildPlan_RotationPassesKeys(t *testing.T) {
	dur, err := shared.NewDurationMs(600000) // 10 min → ~100 segments at 6s
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/media/movie.mkv", Duration: dur}}

	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, onDemandEncrypt: true, hlsAESSecret: []byte("0123456789abcdef0123456789abcdef"), hlsKeyRotateSegments: 10}
	_, err = h.buildPlan(onDemandReq(), "mi-1", item, copyEligibleAV(), h.planOf(onDemandReq(), "mi-1", item, copyEligibleAV()))
	require.NoError(t, err)

	assert.Empty(t, pkg.lastOpts.AESKey, "rotation supersedes the single key")
	assert.Equal(t, 10, pkg.lastOpts.AESRotateSegments)
	assert.GreaterOrEqual(t, len(pkg.lastOpts.AESKeys), 2, "at least two rotation keys")
	assert.Equal(t, "key?i=0", pkg.lastOpts.AESKeys[0].URI)
	assert.Equal(t, h.deriveHLSKeyN("mi-1", 0), pkg.lastOpts.AESKeys[0].Key)
	assert.Equal(t, "key?i=1", pkg.lastOpts.AESKeys[1].URI)
}

func TestBuildPlan_EncryptPassesAESOptions(t *testing.T) {
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, onDemandEncrypt: true, hlsAESSecret: []byte("0123456789abcdef0123456789abcdef")}

	_, err := h.buildPlan(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV(), h.planOf(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV()))
	require.NoError(t, err)
	assert.Len(t, pkg.lastOpts.AESKey, 16, "AES key threaded into the plan options")
	assert.Equal(t, "key", pkg.lastOpts.AESKeyURI)

	// Encryption off → no key in the options.
	pkg2 := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h2 := &hlsVODServe{onDemand: pkg2}
	_, err = h2.buildPlan(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV(), h2.planOf(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV()))
	require.NoError(t, err)
	assert.Empty(t, pkg2.lastOpts.AESKey, "no AES key when encryption is off")
}

// --- track trim (transcoding.hls_ondemand_track_trim) ---

func TestBuildPlan_TrackTrimOff_NoRestriction(t *testing.T) {
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, libSvc: &testFakeStreamsGetter{streams: copyEligibleAV()}}
	_, err := h.buildPlan(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV(), h.planOf(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV()))
	require.NoError(t, err)
	assert.Nil(t, pkg.lastOpts.KeepAudioTrack, "flag off: today's untrimmed behaviour")
}

func TestBuildPlan_TrackTrimOn_ResolvesAudioTrack(t *testing.T) {
	streams := copyEligibleAV() // one audio track (ordinal 0)
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, onDemandTrackTrim: true, libSvc: &testFakeStreamsGetter{streams: streams}}
	_, err := h.buildPlan(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV(), h.planOf(onDemandReq(), "mi-1", onDemandItem(), copyEligibleAV()))
	require.NoError(t, err)
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, 0, *pkg.lastOpts.KeepAudioTrack)
}

func TestBuildPlan_TrackTrimOn_HonoursExplicitAudioTrackQuery(t *testing.T) {
	w, hgt, lvl, ch := 1920, 1080, 40, 2
	streams := []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "h264", Profile: "High", Width: &w, Height: &hgt, Level: &lvl, Keyframes: []int64{0}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Channels: &ch, IsDefault: true},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Channels: &ch, Language: "fre"},
	}
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, onDemandTrackTrim: true, libSvc: &testFakeStreamsGetter{streams: streams}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/master.m3u8?audioTrack=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))

	_, err := h.buildPlan(req, "mi-1", onDemandItem(), streams, h.planOf(req, "mi-1", onDemandItem(), streams))
	require.NoError(t, err)
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, 1, *pkg.lastOpts.KeepAudioTrack, "explicit ?audioTrack= wins over the profile default, same as the ffmpeg pipeline")
}

func TestBuildPlan_TrackTrimOn_NoStreamsServesUntrimmed(t *testing.T) {
	// The caller normally passes commonAuth's streams; an empty slice (edge:
	// unprobed media) must serve every track, never refuse the plan.
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h := &hlsVODServe{onDemand: pkg, onDemandTrackTrim: true}
	_, err := h.buildPlan(onDemandReq(), "mi-1", onDemandItem(), nil, h.planOf(onDemandReq(), "mi-1", onDemandItem(), nil))
	require.NoError(t, err, "missing streams must not refuse the plan")
	assert.Nil(t, pkg.lastOpts.KeepAudioTrack, "best-effort: falls back to every track")
}

func noopSpan() trace.Span { return trace.SpanFromContext(context.Background()) }

// --- Chromecast cast-token propagation into on-demand manifest URIs ---

func TestRebakeManifestURIs_CastToken(t *testing.T) {
	in := "#EXTM3U\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key\",IV=0x00\n" +
		"#EXT-X-MAP:URI=\"od_init.mp4\"\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"od_audio.m3u8\"\n" +
		"#EXTINF:6.0,\n" +
		"od_seg00001.m4s\n"
	out := rebakeManifestURIs(in, "?token=CASTTOK")
	for _, want := range []string{
		"URI=\"key?token=CASTTOK\"",
		"URI=\"od_init.mp4?token=CASTTOK\"",
		"URI=\"od_audio.m3u8?token=CASTTOK\"",
		"od_seg00001.m4s?token=CASTTOK",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in rebaked manifest, got:\n%s", want, out)
		}
	}
	// Idempotent: a URI that already has a query is left alone.
	again := rebakeManifestURIs(out, "?token=CASTTOK")
	if strings.Contains(again, "?token=CASTTOK?token=CASTTOK") {
		t.Errorf("double-appended token on second pass:\n%s", again)
	}
	// Master reference to a child playlist gets suffixed too.
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=5000000\nod_playlist.m3u8\n"
	if mo := rebakeManifestURIs(master, "?token=T"); !strings.Contains(mo, "od_playlist.m3u8?token=T") {
		t.Errorf("master child not suffixed:\n%s", mo)
	}
	// Empty suffix is a no-op.
	if rebakeManifestURIs(in, "") != in {
		t.Error("empty suffix should be a no-op")
	}
}

func TestRebakeDASHManifestURIs_CastToken(t *testing.T) {
	in := `<SegmentTemplate initialization="od_init.mp4" media="od_$Number$.m4s"></SegmentTemplate>`
	out := rebakeDASHManifestURIs(in, "?token=CASTTOK")
	if !strings.Contains(out, `initialization="od_init.mp4?token=CASTTOK"`) {
		t.Errorf("init not suffixed: %s", out)
	}
	if !strings.Contains(out, `media="od_$Number$.m4s?token=CASTTOK"`) {
		t.Errorf("media template not suffixed: %s", out)
	}
	// Already-queried attribute is left alone.
	q := `media="od_$Number$.m4s?x=1"`
	if rebakeDASHManifestURIs(q, "?token=T") != q {
		t.Error("already-queried media attr should be untouched")
	}
}

// The rebaked manifest stays XML: the '&' of a multi-parameter suffix is
// escaped in the attribute (Media3 refused the raw form as malformed), and
// a '$' in the suffix is taken as is, not as a replacement group.
func TestRebakeDASHManifestURIs_StaysWellFormedXML(t *testing.T) {
	in := `<MPD><SegmentTemplate initialization="od_init.mp4" media="od_seg$Number%05d$.m4s"/></MPD>`
	out := rebakeDASHManifestURIs(in, "?v=v0.32.0&token=T&audioCodecs=aac&x=$1")
	assert.Contains(t, out, `initialization="od_init.mp4?v=v0.32.0&amp;token=T&amp;audioCodecs=aac&amp;x=$1"`)
	assert.Contains(t, out, `media="od_seg$Number%05d$.m4s?v=v0.32.0&amp;token=T&amp;audioCodecs=aac&amp;x=$1"`)
	var doc struct{}
	require.NoError(t, xml.Unmarshal([]byte(out), &doc))
}

// The mkvgo packager rung must NOT inherit the ffmpeg copy rung's preconditions
// (a wired copyProducer, cache room for a full copy): mkvgo is STATELESS. The
// plan's strategy reads the packager's own gate (VideoCopyEligible), so a
// disabled ffmpeg copy rung leaves the video on the packager.
func TestHandlerPlan_PackagerIndependentOfFFmpegCopyRung(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.copyProducer = nil // operator disabled the ffmpeg copy/remux rung

	d := planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()).Plan.Delivery
	assert.Equal(t, apptranscoding.EngineMkvgo, d.Video, "mkvgo packages without ffmpeg: a disabled copy rung must not disable it")
}

// countingStreamsGetter fails the test intent if the plan builder re-fetches
// streams: commonAuth already fetched them for this very request.
type countingStreamsGetter struct {
	testFakeStreamsGetter
	calls atomic.Int32
}

func (c *countingStreamsGetter) GetMediaStreams(ctx context.Context, id string) ([]*domainlibrary.MediaStream, error) {
	c.calls.Add(1)
	return c.testFakeStreamsGetter.GetMediaStreams(ctx, id)
}

// The trim path used to re-query Postgres for the streams of EVERY on-demand
// sub-resource (playlist, init, each segment) although commonAuth had just
// fetched them for the same request (~3.4 free queries/s at 20 viewers).
// buildPlan must reuse the streams the caller already holds - zero lookups.
func TestBuildPlan_TrackTrimOn_ReusesAuthStreams_NoRefetch(t *testing.T) {
	streams := copyEligibleAV()
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	counter := &countingStreamsGetter{}
	h := &hlsVODServe{onDemand: pkg, onDemandTrackTrim: true, libSvc: counter}
	_, err := h.buildPlan(onDemandReq(), "mi-1", onDemandItem(), streams, h.planOf(onDemandReq(), "mi-1", onDemandItem(), streams))
	require.NoError(t, err)
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, 0, *pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, int32(0), counter.calls.Load(), "buildPlan must reuse commonAuth's streams, not re-query")
}

// With the fallback rung enabled, the hybrid master advertises ONE low
// transcoded rung after the copy variant: the lowest profile of the same
// request's natural vd=transcode plan, addressed as stream_0 with THAT plan's
// own baked suffix (vd pin + fp seal). The copy path is otherwise
// single-variant - a throughput collapse then freezes the picture instead of
// degrading it, which is the failure this rung exists to absorb.
func TestBuildHybridMaster_FallbackRung(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts" // audio must be re-encoded → hybrid master

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)

	assert.Contains(t, master, "od_playlist.m3u8", "the copy variant is still served by the packager")
	assert.Contains(t, master, "stream_0.m3u8", "the fallback rung rides the ffmpeg ladder")
	assert.Less(t, strings.Index(master, "od_playlist.m3u8"), strings.Index(master, "stream_0.m3u8"),
		"copy stays the first listed variant")

	var fbURI string
	for line := range strings.SplitSeq(master, "\n") {
		if strings.HasPrefix(line, "stream_0.m3u8") {
			fbURI = line
		}
	}
	require.NotEmpty(t, fbURI)
	assert.Contains(t, fbURI, "vd=transcode", "the rung pins ITS plan's video decision")
	assert.Contains(t, fbURI, "fp=", "the rung seals ITS plan's fingerprint")
	assert.NotContains(t, fbURI, "vd=copy")
	assert.NotContains(t, fallbackInf(master), "AUDIO=", "its plan muxes its audio here: no group")
}

func fallbackInf(master string) string {
	lines := strings.Split(master, "\n")
	for i, line := range lines {
		if i > 0 && strings.HasPrefix(line, "stream_0.m3u8") {
			return lines[i-1]
		}
	}
	return ""
}

// With the delay probes wired (production), the rung's own plan serves its
// audio as renditions and its segments are video-only (measured on a dev
// server: the rung's init holds one h264 track). The rung must then
// name this master's audio group, or a player on it has no sound (ExoPlayer)
// or plays a group the master never tied to it (hls.js).
func TestBuildHybridMaster_FallbackRung_VideoOnlyPlaysTheAudioGroup(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true
	h.frameRateProbe = func(context.Context, string) float64 { return 24 }
	h.encoderReorderProbe = func(context.Context, string, string, string, []string) (int, bool) { return 2, true }

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	inf := fallbackInf(master)
	require.NotEmpty(t, inf, "premise: the fallback rung is advertised")
	assert.Contains(t, inf, `AUDIO="aud"`)
	assert.Contains(t, inf, `CODECS="avc1.`)
	assert.Contains(t, inf, `,mp4a.40.2"`, "the group's codec, as on the copy rung")
}

// The rung must buy a real drop: on a source already lean enough that the
// lowest transcode saves nothing (peak within 2x), the master stays
// single-variant - an extra variant there is switching risk for zero relief.
func TestBuildHybridMaster_FallbackRung_SkippedOnLeanSource(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 1_500_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	assert.Contains(t, master, "od_playlist.m3u8")
	assert.NotContains(t, master, "stream_0.m3u8",
		"lowest transcode rung within 2x of the copy peak → no fallback advertised")
}

// Flag off = today's master, bit-for-bit single-variant (the operator opt-out,
// and the shape every pre-feature client was validated against).
func TestBuildHybridMaster_FallbackRung_FlagOff(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = false

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	assert.NotContains(t, master, "stream_0.m3u8")
}

// A cast receiver never gets the rung: CAF never dives onto an in-master rung
// by itself (an operator box, variant pinned through 9 minutes of
// freeze - the receiver's abr=floor reload is the rescue path instead), and
// the mux/demux-asymmetric master it creates stalls the Chromecast HD's MPL
// before a single media fetch (master fetched twice, then zero
// playlist/segment requests, no ERROR event, spinner forever - while the same
// TV played a muxed transcode ladder for 25 minutes the same afternoon).
func TestBuildHybridMaster_FallbackRung_SkippedForCast(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	req := onDemandReq()
	req = req.WithContext(context.WithValue(req.Context(), streamTokenCtxKey,
		&shared.StreamToken{UserID: "u1", ProfileID: "p1", MediaItemID: "m1", Scope: shared.ScopeStream, Cast: true}))

	master, _, err := h.buildHybridMaster(req, "m1", item, streams, planFor(t, h, req, item, streams), nil)
	require.NoError(t, err)
	assert.Contains(t, master, "od_playlist.m3u8", "the copy variant still serves")
	assert.NotContains(t, master, "stream_0.m3u8",
		"a cast master stays single-variant: the rung CAF never takes must not poison its MPL")
}

// lineItem is a copyable 1080p source whose copy pushes bitrateBps down the
// line (the plan's SourcePeakKbps).
func lineItem(t *testing.T, bitrateBps int64) *domainlibrary.MediaItem {
	t.Helper()
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	return &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: bitrateBps,
	}}
}

// lineReq is onDemandReq with the receiver's line constraints set.
func lineReq(maxKbps string, floor bool) *http.Request {
	req := onDemandReq()
	q := req.URL.Query()
	if maxKbps != "" {
		q.Set("maxKbps", maxKbps)
	}
	if floor {
		q.Set("abr", "floor")
	}
	req.URL.RawQuery = q.Encode()
	return req
}

// lineHandler is the copy handler with a manifest generator: the ffmpeg
// master path renders the fitted plan.
func lineHandler(t *testing.T) *hlsVODServe {
	t.Helper()
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true
	return h
}

// masterOf renders the ffmpeg master the handler serves for a resolved plan.
func masterOf(t *testing.T, h *hlsVODServe, req *http.Request, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan) string {
	t.Helper()
	in, err := h.buildManifestInputWith(req, "m1", item, streams, rp)
	require.NoError(t, err)
	master, err := h.manifestGen.Master(in)
	require.NoError(t, err)
	return master
}

// ?abr=floor is the survival mode the cast receiver's starvation rescue asks
// for: the announced rung exists but CAF never dives onto it by itself
// (measured on an operator box, variant pinned through 9 minutes
// of freeze), so the receiver reloads with this param and the PLAN fits
// itself to the lowest transcoded rung; the master the adapter renders is
// MONO-VARIANT and the variant URI carries the rung's LADDER index.
func TestLineFit_FloorServesOnlyTheLowestRung(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 4_000_000)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	req := lineReq("", true)

	rp := planFor(t, h, req, item, streams)
	require.False(t, rp.IsCopy, "floor must resolve to a transcode on a fat copy-eligible source")
	assert.Equal(t, apptranscoding.LineFit{Single: true, Rung: 0}, rp.Plan.Fit)
	assert.Contains(t, rp.Decision.TranscodeReasons, "abr_floor_requested")

	master := masterOf(t, h, req, item, streams, rp)
	assert.Equal(t, 1, strings.Count(master, "#EXT-X-STREAM-INF"), "floor is mono-variant by definition")
	assert.NotContains(t, master, "od_playlist.m3u8", "the copy variant must NOT be offered in survival mode")
	assert.Contains(t, master, "stream_0.m3u8")
	assert.Contains(t, master, "vd=transcode", "the rung pins its plan")
	assert.Contains(t, master, "abr=floor", "the constraint is a plan input: baked like the pins")
	assert.Contains(t, master, "fp=", "the rung seals its fingerprint")
}

// transcodedLineReq is lineReq for a receiver that decodes h264 only: on an
// HEVC source the natural plan is a transcode, the shaped ladder its master.
func transcodedLineReq(maxKbps string, floor bool) *http.Request {
	req := lineReq(maxKbps, floor)
	q := req.URL.Query()
	q.Set("videoCodecs", "h264")
	req.URL.RawQuery = q.Encode()
	return req
}

// hevcSourceAV is copyEligibleAV with an HEVC video track: a receiver without
// HEVC gets a transcode ladder from the first master on.
func hevcSourceAV() []*domainlibrary.MediaStream {
	streams := copyEligibleAV()
	streams[0].Codec = "hevc"
	streams[0].Profile = "Main"
	return streams
}

// A title the receiver cannot decode is a transcode from the first master,
// and its rescue reload (?abr=floor) must narrow THAT ladder too: a TV whose
// decoder dropped frames on the top H.264 rung reloaded on the floor and was
// served the same four rungs again, so the rescue never rescued (image gone,
// sound on, until the receiver gave up).
func TestLineFit_FloorNarrowsATranscodedPlanToo(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 20_000_000)
	streams := hevcSourceAV()

	natural := planFor(t, h, transcodedLineReq("", false), item, streams)
	require.False(t, natural.IsCopy, "premise: an HEVC source for an h264-only receiver transcodes")
	require.Greater(t, len(natural.Profiles), 1, "premise: a ladder with more than one rung")
	require.False(t, natural.Plan.Fit.Single)
	assert.Equal(t, len(natural.Profiles), strings.Count(masterOf(t, h, transcodedLineReq("", false), item, streams, natural), "#EXT-X-STREAM-INF"),
		"the unconstrained master offers the whole ladder")

	req := transcodedLineReq("", true)
	rp := planFor(t, h, req, item, streams)
	require.False(t, rp.IsCopy)
	assert.Equal(t, apptranscoding.LineFit{Single: true, Rung: 0}, rp.Plan.Fit)
	assert.Equal(t, natural.Plan.FingerprintHash, rp.Plan.FingerprintHash, "same sessions and cache as the unconstrained viewer")
	assert.Contains(t, rp.Decision.TranscodeReasons, "abr_floor_requested")

	master := masterOf(t, h, req, item, streams, rp)
	assert.Equal(t, 1, strings.Count(master, "#EXT-X-STREAM-INF"), "floor is mono-variant on a transcoded plan as on a copy")
	assert.Contains(t, master, "stream_0.m3u8", "the lowest rung, by its ladder index")
	assert.Contains(t, master, "abr=floor")
	assert.Contains(t, master, "fp=")
}

// The receiver's measured line narrows a transcoded ladder to the highest
// rung it carries, so a rung the line cannot feed is never offered: the
// incident's receiver measured 13 Mbps and was still offered the 15 Mbps rung.
func TestLineFit_LineNarrowsATranscodedPlanToTheRungItCarries(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 20_000_000)
	streams := hevcSourceAV()

	natural := planFor(t, h, transcodedLineReq("", false), item, streams)
	require.Greater(t, len(natural.Profiles), 1)
	top := natural.Profiles[len(natural.Profiles)-1]
	line := (top.VideoBitrate+top.AudioBitrate)*10/12 - 1 // just under what the top rung needs
	want := 0
	for i, p := range natural.Profiles {
		if (p.VideoBitrate+p.AudioBitrate)*12 <= line*10 {
			want = i
		}
	}
	require.Less(t, want, len(natural.Profiles)-1, "premise: the line does not carry the top rung")

	req := transcodedLineReq(strconv.FormatInt(line, 10), false)
	rp := planFor(t, h, req, item, streams)
	assert.Equal(t, apptranscoding.LineFit{Single: true, Rung: want}, rp.Plan.Fit)
	assert.Contains(t, rp.Decision.TranscodeReasons, "client_line_exceeded")

	master := masterOf(t, h, req, item, streams, rp)
	assert.Equal(t, 1, strings.Count(master, "#EXT-X-STREAM-INF"))
	assert.Contains(t, master, fmt.Sprintf("stream_%d.m3u8", want))
	assert.NotContains(t, master, fmt.Sprintf("stream_%d.m3u8", len(natural.Profiles)-1), "the rung the line cannot feed is not offered")
}

// Cast incident: the cast froze with a FULL buffer on a 6.87 Mbps copy
// stream, and the analysis concluded that "the box has nowhere to fall back
// to". True of the MASTER (copyFallbackVariant returns nil for any cast
// receiver, see TestBuildHybridMaster_FallbackRung_SkippedForCast) but FALSE
// of the server: the ?abr=floor escape hatch exists and answers a cast token
// like any other.
func TestLineFit_FloorStaysAvailableToACastReceiver(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 6_870_000)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	req := lineReq("", true)
	req = req.WithContext(context.WithValue(req.Context(), streamTokenCtxKey,
		&shared.StreamToken{UserID: "u1", ProfileID: "p1", MediaItemID: "m1", Scope: shared.ScopeStream, Cast: true}))

	rp := planFor(t, h, req, item, streams)
	require.True(t, rp.Plan.Fit.Single, "a cast receiver must get the survival rung when it asks for it")
	master := masterOf(t, h, req, item, streams, rp)
	assert.Equal(t, 1, strings.Count(master, "#EXT-X-STREAM-INF"))
	assert.NotContains(t, master, "od_playlist.m3u8", "the copy rung must not be offered in survival mode")
	assert.Contains(t, master, "vd=transcode")
}

// The variant URI must carry its baked query exactly ONCE (seen in prod:
// a pre-suffixed URI doubled it, "...?ad=transcode&...?vd=..." inherited by
// every segment URI of the rescue path). And it must be SERVEABLE: the child
// request re-derives its plan from the baked query alone and the recomputed
// fingerprint must equal the sealed one, or refuseStaleFP answers 410 and the
// rung is dead on arrival.
func TestLineFit_VariantURICarriesItsQueryOnceAndResolvesTheSealedPlan(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 4_000_000)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	req := lineReq("", true)

	rp := planFor(t, h, req, item, streams)
	require.True(t, rp.Plan.Fit.Single)
	master := masterOf(t, h, req, item, streams, rp)
	var variant string
	for line := range strings.SplitSeq(master, "\n") {
		if strings.HasPrefix(line, "stream_0.m3u8") {
			variant = line
		}
	}
	require.NotEmpty(t, variant)
	assert.Equal(t, 1, strings.Count(variant, "?"), "one URI, one query: %s", variant)
	assert.Equal(t, 1, strings.Count(variant, "vd=transcode"), "the baked suffix must not double: %s", variant)

	child := onDemandReq()
	child.URL.RawQuery = variant[strings.Index(variant, "?")+1:]
	crp := planFor(t, h, child, item, streams)
	assert.Equal(t, rp.FPHash, crp.FPHash, "the child resolves the plan the master sealed")
	assert.False(t, crp.Plan.Fit.Single, "a child indexes the full ladder; the master's verdict rides its pin")
}

// ?maxKbps=<measured> is the receiver's own bitrate measurement (its network
// stack included - old cast runtimes cap well under the wire speed, proven on
// an operator box). Copy-first stays the rule: the line only bites
// when it cannot carry the copy.
func TestLineFit_CopyFirstWhenTheLineCarriesIt(t *testing.T) {
	h := lineHandler(t)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	rp := planFor(t, h, lineReq("12000", false), lineItem(t, 4_000_000), streams)
	assert.True(t, rp.IsCopy, "a measure that carries the copy with margin leaves the copy plan alone")
	assert.False(t, rp.Plan.Fit.Single)
}

// When the line cannot carry the copy the plan fits itself to the HIGHEST
// rung that fits - mono-variant, so the receiver's own ABR (the atrophied
// muscle) is never needed - and the variant URI carries that rung's LADDER
// index: the plan's ladder is the natural transcode one, shared with any
// other transcode viewer of the title.
func TestLineFit_PicksTheHighestFittingRung(t *testing.T) {
	h := lineHandler(t)
	item := lineItem(t, 7_400_000)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	const maxKbps = 6000

	// Expected rung: the same rule, computed from the same natural transcode
	// plan - no hardcoded ladder.
	rT := onDemandReq()
	qq := rT.URL.Query()
	qq.Set("vd", "transcode")
	rT.URL.RawQuery = qq.Encode()
	rpT := planFor(t, h, rT, item, streams)
	require.NotEmpty(t, rpT.Profiles)
	want := 0
	for i, p := range rpT.Profiles {
		if (p.VideoBitrate+p.AudioBitrate)*12 <= maxKbps*10 {
			want = i
		}
	}

	req := lineReq("6000", false)
	rp := planFor(t, h, req, item, streams)
	require.False(t, rp.IsCopy, "a 7.4 Mbps copy cannot ride a 6 Mbps measure - the plan must fit a rung")
	assert.Equal(t, apptranscoding.LineFit{Single: true, Rung: want}, rp.Plan.Fit)
	assert.Equal(t, rpT.FPHash, rp.FPHash, "the fitted plan IS the natural transcode plan: same sessions, same cache")
	assert.Contains(t, rp.Decision.TranscodeReasons, "client_line_exceeded")

	master := masterOf(t, h, req, item, streams, rp)
	assert.Equal(t, 1, strings.Count(master, "#EXT-X-STREAM-INF"), "fitted master is mono-variant")
	assert.Contains(t, master, fmt.Sprintf("stream_%d.m3u8", want),
		"the variant URI must carry the LADDER index of the chosen rung, or the fp seal serves the wrong profile")
	assert.Contains(t, master, "maxKbps=6000")
	assert.NotContains(t, master, "od_playlist.m3u8")
	// The DASH manifest names the same rung's fragments (stream_<rung>_*).
	in, err := h.buildManifestInputWith(req, "m1", item, streams, rp)
	require.NoError(t, err)
	require.Positive(t, want, "a rung above the first, or the index proves nothing")
	assert.Equal(t, want, in.FirstRungIndex)
}

func TestServeBitrateTest_StreamsTheRequestedSize(t *testing.T) {
	h := newCopyTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/bitrate-test?size=100000", nil)
	w := httptest.NewRecorder()
	h.serveBitrateTest(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 100000, w.Body.Len())
	assert.Equal(t, "no-store", w.Result().Header.Get("Cache-Control"))

	// The size is capped: a client cannot turn the measure into a bandwidth drain.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/bitrate-test?size=999999999", nil)
	w = httptest.NewRecorder()
	h.serveBitrateTest(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, bitrateTestMaxBytes, w.Body.Len())

	// No size: a sane default the receiver can time in ~1s on a slow link.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/bitrate-test", nil)
	w = httptest.NewRecorder()
	h.serveBitrateTest(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, bitrateTestDefaultBytes, w.Body.Len())
}

// A lean source has no rung meaningfully below the copy: the floor leaves the
// copy plan alone rather than fitting a pointless sidegrade.
func TestLineFit_FloorRefusedOnLeanSource(t *testing.T) {
	h := lineHandler(t)
	streams := copyEligibleAV()
	streams[1].Codec = "dts"
	rp := planFor(t, h, lineReq("", true), lineItem(t, 1_500_000), streams)
	assert.True(t, rp.IsCopy)
	assert.False(t, rp.Plan.Fit.Single)
}

func TestBuildHybridMaster_FallbackRung_URIResolvesCoherently(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	var fbURI string
	for line := range strings.SplitSeq(master, "\n") {
		if strings.HasPrefix(line, "stream_0.m3u8") {
			fbURI = line
		}
	}
	require.NotEmpty(t, fbURI, "premise: the fallback rung is advertised")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/"+fbURI, nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	w := httptest.NewRecorder()
	h.serveVariant(w, req, "m1", "stream_0.m3u8", item, streams, noopSpan())

	require.Equal(t, http.StatusOK, w.Code, "sealed fp must match the re-derived plan (410 = dead rung): %s", w.Body.String())
	body := w.Body.String()
	assert.Contains(t, body, "#EXT-X-PLAYLIST-TYPE:VOD")
	assert.Contains(t, body, "stream_0_", "segment URIs address rung 0")
	assert.Contains(t, body, "vd=transcode", "segments inherit the transcode pin")
}

// The exact shape of a reported playback: a 4K remux whose audio is one
// TrueHD/Atmos track plus several AC-3 5.1 ones, played by a receiver that
// decodes AC-3 natively. audioAllCopyEligible is all-or-nothing, so the single
// un-carriable TrueHD track sent all three AC-3 tracks through Evey's AAC
// encoder - for a track the viewer was not playing. Trimming the presentation
// to the selected track is what lets it be carried verbatim.
func multiTrackTrueHDPlusAC3() []*domainlibrary.MediaStream {
	w, hgt, level := 3840, 2160, 153
	ch := 6
	return []*domainlibrary.MediaStream{
		{
			StreamType: domainlibrary.StreamTypeVideo,
			Codec:      "h264",
			Profile:    "High",
			Width:      &w,
			Height:     &hgt,
			Level:      &level,
			Keyframes:  []int64{0, 6000, 12000},
		},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "truehd", Channels: &ch},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: &ch, IsDefault: true},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "ac3", Channels: &ch},
	}
}

// A receiver that decodes AC-3 and takes 6 channels, asking for the 2nd AC-3
// track (audio ordinal 2).
func ac3ReceiverReq() *http.Request {
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac,ac3&containers=mp4&maxAudioChannels=6&audioTrack=2", nil)
	return req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
}

// One uncarriable track (TrueHD) no longer poisons the rest, nor is it
// dropped from the master: the selected AC-3 track rides the packager, the
// TrueHD stays listed beside it on ffmpeg's rendition.
func TestHandlerPlan_SelectedCarriableTrackRidesThePackagerBesideTheOthers(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}

	rp := planFor(t, h, ac3ReceiverReq(), onDemandItem(), multiTrackTrueHDPlusAC3())
	require.Equal(t, "copy", rp.Decision.AudioDecision, "an AC-3 5.1 track on an AC-3/6-channel receiver is a copy")
	assert.Equal(t, apptranscoding.DeliveryStrategy{Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineMkvgo, AudioPerTrack: true}, rp.Plan.Delivery,
		"the selected AC-3 track is the packager's, every track keeps its rendition")

	// Without the rendition pipeline nothing can serve the TrueHD: the
	// presentation is trimmed to the selected track, as before.
	h.audioRenditionEnabled, h.audio = false, nil
	rp = planFor(t, h, ac3ReceiverReq(), onDemandItem(), multiTrackTrueHDPlusAC3())
	assert.Equal(t, apptranscoding.DeliveryStrategy{Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineMkvgo, AudioTrimmed: true}, rp.Plan.Delivery,
		"no pipeline for the other tracks: trimmed to the selected AC-3")
}

func TestHandlerPlan_SelectedTrackItselfUncarriableIsHybrid(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264&audioCodecs=aac,ac3,truehd&containers=mp4&maxAudioChannels=8&audioTrack=0", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))

	d := planFor(t, h, req, onDemandItem(), multiTrackTrueHDPlusAC3()).Plan.Delivery
	assert.Equal(t, apptranscoding.DeliveryStrategy{Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineFFmpeg, AudioPerTrack: true}, d,
		"TrueHD is the selected track and CMAF cannot carry it: its rendition is ffmpeg's in the hybrid master")
}

func TestHandlerPlan_StereoOnlyClientStillFolds(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264&audioCodecs=aac,ac3&containers=mp4&maxAudioChannels=2&audioTrack=2", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))

	rp := planFor(t, h, req, onDemandItem(), multiTrackTrueHDPlusAC3())
	require.NotEqual(t, "copy", rp.Decision.AudioDecision, "5.1 into a 2-channel output has to be folded")
	assert.Equal(t, apptranscoding.EngineFFmpeg, rp.Plan.Delivery.Audio, "a folded track is re-encoded, trimmed or not")
}

// End to end through the serve path: the master comes from the packager (not
// the hybrid AAC one) and the plan it built was trimmed to the selected track.
func TestTryServePlanMaster_TrimsToTheCarriableTrack(t *testing.T) {
	h := newCopyTestHandler(t)
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{
		resources: map[string][]byte{"master.m3u8": []byte("#EXTM3U\nod_playlist.m3u8\n")},
	}}
	h.onDemand = pkg

	w := httptest.NewRecorder()
	served, _ := h.servePackagerMaster(w, ac3ReceiverReq(), "m1", onDemandItem(), multiTrackTrueHDPlusAC3(), planFor(t, h, ac3ReceiverReq(), onDemandItem(), multiTrackTrueHDPlusAC3()), noopSpan())

	assert.True(t, served, "the AC-3 track is carriable once the presentation is trimmed to it")
	assert.Contains(t, w.Body.String(), "od_playlist.m3u8", "served by the packager, no ffmpeg audio encoder")
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack, "the plan must be trimmed, or the dropped TrueHD track would renumber the rest")
	assert.Equal(t, 2, *pkg.lastOpts.KeepAudioTrack, "trimmed to the REQUESTED track, not the first one")
}

// qsvHEVCCapability is a production box (UHD 630, QSV primary, HEVC
// route proven): the resolver upgrades an HEVC-capable client's transcode to a
// GPU HEVC on it.
func qsvHEVCCapability() domaintranscoding.EncodeCapability {
	routes := []string{domaintranscoding.HWRouteSDR, domaintranscoding.HWRouteHEVC, domaintranscoding.HWRouteSource10Bit, domaintranscoding.HWRouteDecoupled}
	return domaintranscoding.EncodeCapability{
		SoftwareMaxHeight: 1080, SoftwareHDRMaxHeight: 720, HWMaxHeight: 2160,
		ProbeVersion: domaintranscoding.CapabilityProbeVersion,
		HWBackend:    "qsv", HWDevice: "/dev/dri/renderD128", HWCodecs: []string{"h264", "hevc"},
		HWDecodeCodecs: []string{"h264", "hevc", "hevc10"}, HWRoutes: routes,
		Backends: []domaintranscoding.HWBackendCap{{
			Backend: "qsv", Device: "/dev/dri/renderD128", Codecs: []string{"h264", "hevc"},
			DecodeCodecs: []string{"h264", "hevc", "hevc10"}, Routes: routes,
		}},
	}
}

// A series episode, on mobile: the hybrid master's fallback rung read
// CODECS="avc1…" while ffmpeg ran hevc_qsv under the very hash the master
// sealed - the HEVC-capable phone dropped from an H.264 copy onto an HEVC
// transcode and froze. The rung must (a) keep the copy rung's codec family and
// (b) advertise exactly what the plan its URL resolves to will encode.
func TestBuildHybridMaster_FallbackRung_KeepsCopyCodec_OnHEVCCapableGPUAndClient(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true
	h.hwAccelEnabled = func() bool { return true }
	h.capability = func() domaintranscoding.HostCapabilitySnapshot { return (qsvHEVCCapability()).Snapshot() }

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{
		Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 12_000_000,
	}}
	streams := copyEligibleAV()
	streams[1].Codec = "dts"

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, streams, planFor(t, h, onDemandReq(), item, streams), nil)
	require.NoError(t, err)
	var fbInf, fbURI string
	lines := strings.Split(master, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "stream_0.m3u8") {
			fbURI, fbInf = line, lines[i-1]
		}
	}
	require.NotEmpty(t, fbURI, "premise: the fallback rung is advertised")
	assert.Contains(t, fbURI, "vc=h264", "the rung pins the copy rung's codec")
	assert.Contains(t, fbInf, `CODECS="avc1.`, "the rung advertises the copy rung's codec family: %s", fbInf)

	// The URL re-resolved at segment time must encode what the master said.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/"+fbURI, nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	fp, err := h.buildFingerprint(req, "m1", item, streams)
	require.NoError(t, err)
	assert.Equal(t, "h264", fp.VideoCodec, "the encoder's codec follows the advertised one")
	assert.Equal(t, "qsv", fp.HWAccel, "the pin changes the codec, not the GPU route")

	// Same client, same GPU, no pin: the natural transcode IS an HEVC one - the
	// case the rung must not inherit.
	nat, err := h.buildFingerprint(func() *http.Request {
		r := onDemandReq()
		q := r.URL.Query()
		q.Set("vd", "transcode")
		r.URL.RawQuery = q.Encode()
		return r
	}(), "m1", item, streams)
	require.NoError(t, err)
	assert.Equal(t, "hevc", nat.VideoCodec, "premise: without the pin the transcode is upgraded to HEVC")
}

// hevcSDRAV / hevcHDRAV: copy-eligible sources for the ABR-compat gate tests.
// Both carry a keyframe index (copy needs it) + a re-encode-forced audio track
// (dts) so the hybrid master path is exercised exactly like TestBuildHybridMaster_FallbackRung.
func hevcSDRAV() []*domainlibrary.MediaStream {
	w, hgt, level := 1920, 1080, 120
	ch := 2
	return []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "hevc", Profile: "Main", Width: &w, Height: &hgt, Level: &level, Keyframes: []int64{0, 6000, 12000}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "dts", Channels: &ch, IsDefault: true},
	}
}

func hevcHDRAV() []*domainlibrary.MediaStream {
	w, hgt, level := 3840, 2160, 153
	ch := 2
	pq := "smpte2084"
	return []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "hevc", Profile: "Main 10", Width: &w, Height: &hgt, Level: &level, ColorTransfer: &pq, Keyframes: []int64{0, 6000, 12000}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "dts", Channels: &ch, IsDefault: true},
	}
}

// Same codec family, same range: an HEVC(SDR) copy gets an HEVC(SDR) fallback
// rung (the vc= pin keeps the family, software x265 encodes it SDR). The player
// may auto-drop onto it - same ABR group, no decoder swap - so it IS advertised.
// The "HEVC copy -> HEVC fallback: switch normal" leg of the freeze fix.
func TestBuildHybridMaster_FallbackRung_HEVCSource_SameGroupAdvertised(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 12_000_000}}

	master, _, err := h.buildHybridMaster(onDemandReq(), "m1", item, hevcSDRAV(), planFor(t, h, onDemandReq(), item, hevcSDRAV()), nil)
	require.NoError(t, err)
	assert.Contains(t, master, "od_playlist.m3u8")
	assert.Contains(t, master, "stream_0.m3u8",
		"HEVC-SDR copy + HEVC-SDR fallback are the same ABR group → fallback advertised")
}

// Different ABR group: an HEVC HDR (10-bit PQ) copy rung next to a tonemapped
// SDR 8-bit low transcode. Same-or-different codec, but the dynamic range/bit
// depth differ, so an auto-drop would reconfigure the decoder and freeze the
// picture (Lanterns-class). The rung MUST be omitted - the master stays
// single-variant and any drop is an explicit source handoff, never ABR.
// The "H.264/HDR copy -> incompatible fallback: never a direct ABR switch" leg.
func TestBuildHybridMaster_FallbackRung_SkippedOnIncompatibleGroup(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.copyFallbackRung = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 60_000_000}}

	// hdr=1 so the HDR HEVC source is copy-eligible (raw PQ passthrough); the
	// low transcode fallback tonemaps to SDR → a different ABR group.
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))

	master, _, err := h.buildHybridMaster(req, "m1", item, hevcHDRAV(), planFor(t, h, req, item, hevcHDRAV()), nil)
	require.NoError(t, err)
	assert.Contains(t, master, "od_playlist.m3u8", "the HDR copy variant is still served")
	assert.NotContains(t, master, "stream_0.m3u8",
		"HDR copy + SDR fallback are different ABR groups → fallback omitted (no auto codec/range swap)")
}

// The plan decided the packager; the source does not package (no Cues index).
// serveMaster serves the ffmpeg path for the SAME plan and says so: the plan
// is not rewritten, the fallback is counted by reason, and it is not a
// disagreement (the adapter re-decided nothing - the runtime could not obey).
func TestServeMaster_PackagerUnbuildable_ExplicitFallbackKeepsThePlan(t *testing.T) {
	item := onDemandItem()
	item.ID = "m1"
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item.File.Duration = dur
	streams := copyEligibleAV()
	h, _ := buildVODHandler(t, &testFakeStreamsGetter{item: item, streams: streams}, allowAll(), testFakeParentalChecker{})
	h.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("no Cues index")}

	// The plan the handler resolves for this request names the packager.
	req := onDemandReq()
	rp, err := h.probePlan(req, "m1", item, streams)
	require.NoError(t, err)
	require.Equal(t, apptranscoding.EngineMkvgo, rp.Plan.Delivery.Video, "precondition: the plan's video engine is the packager")

	fallbacks := func() int {
		return int(testutil.ToFloat64(metrics.HLSVODDeliveryFallbacks.WithLabelValues(fallbackPackagerUnbuildable)))
	}
	disagreements := func() int {
		return int(testutil.ToFloat64(metrics.HLSVODDeliveryDisagreements.WithLabelValues("copy/mkvgo+mkvgo", "transcode/ffmpeg+ffmpeg")))
	}
	before, beforeDis := fallbacks(), disagreements()

	w := doVODRequestQ(h, "m1", "master.m3u8", "videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4")

	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "od_", "the ffmpeg path served the master")
	assert.Equal(t, before+1, fallbacks(), "the fallback is counted by reason")
	assert.Equal(t, beforeDis, disagreements(), "a declared fallback is not a disagreement")
	assert.Equal(t, "ffmpeg", w.Header().Get("X-Evey-Served-By"), "the ffmpeg path wrote the master")
	again, err := h.probePlan(req, "m1", item, streams)
	require.NoError(t, err)
	assert.Equal(t, rp.Plan.Delivery, again.Plan.Delivery, "the plan is not rewritten by the runtime outcome")
}

// End to end: a floor request on a packager-served title is served by the
// ffmpeg path because the PLAN says so (Delivery ffmpeg, Fit on the lowest
// rung) - the adapter re-pinned nothing, recorded what it served, and the
// disagreement counter (an invariant) did not move.
func TestServeMaster_LineFit_TheFFmpegPathServesTheFittedPlan(t *testing.T) {
	item := onDemandItem()
	item.ID = "m1"
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item.File.Duration = dur
	item.File.Bitrate = 6_870_000
	streams := copyEligibleAV()
	h, _ := buildVODHandler(t, &testFakeStreamsGetter{item: item, streams: streams}, allowAll(), testFakeParentalChecker{})
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}

	natural, err := h.probePlan(onDemandReq(), "m1", item, streams)
	require.NoError(t, err)
	require.Equal(t, apptranscoding.EngineMkvgo, natural.Plan.Delivery.Video, "precondition: without the floor the packager serves this title")

	disagreements := func() int {
		return int(testutil.ToFloat64(metrics.HLSVODDeliveryDisagreements.WithLabelValues("copy/mkvgo+mkvgo", "transcode/ffmpeg+ffmpeg")))
	}
	before := disagreements()
	w := doVODRequestQ(h, "m1", "master.m3u8", "videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&abr=floor")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := w.Body.String()
	assert.Equal(t, "ffmpeg", w.Header().Get("X-Evey-Served-By"))
	assert.NotContains(t, body, "od_", "the fitted plan is ffmpeg's, not the packager's")
	assert.Equal(t, 1, strings.Count(body, "#EXT-X-STREAM-INF"), "mono-variant")
	assert.Contains(t, body, "stream_0.m3u8")
	assert.Contains(t, body, "abr=floor")
	assert.Equal(t, before, disagreements(), "the plan named ffmpeg and ffmpeg served: no disagreement")
}

// An adapter serving an engine the plan did not name, with no fallback
// declared, is an invariant violation: counted on the disagreement counter.
func TestCheckDelivery_UndeclaredDifferenceIsADisagreement(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	rp := planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV())
	require.Equal(t, apptranscoding.EngineMkvgo, rp.Plan.Delivery.Video)

	served := apptranscoding.DeliveryPath{VideoCopy: true, VideoEngine: apptranscoding.EngineFFmpeg, AudioEngine: apptranscoding.EngineFFmpeg}
	counter := metrics.HLSVODDeliveryDisagreements.WithLabelValues("copy/mkvgo+mkvgo", "copy/ffmpeg+ffmpeg")
	before := int(testutil.ToFloat64(counter))
	h.checkDelivery(onDemandReq(), "m1", rp, served, "")
	assert.Equal(t, before+1, int(testutil.ToFloat64(counter)))

	// The same difference with a declared fallback is a runtime outcome, not a disagreement.
	h.checkDelivery(onDemandReq(), "m1", rp, served, fallbackPackagerUnbuildable)
	assert.Equal(t, before+1, int(testutil.ToFloat64(counter)))
	// And a served path equal to the plan's is neither.
	h.checkDelivery(onDemandReq(), "m1", rp, rp.Plan.Delivery.Planned(rp.Plan.Route), "")
	assert.Equal(t, before+1, int(testutil.ToFloat64(counter)))
}

// A file stored in one-track blocks plays through the packager alone (mkvgo
// 0.33 reads it track by track): its whole presentation is served, anything
// ffmpeg would read - a hybrid audio, a packager that cannot build it, the
// ffmpeg segments - keeps the typed re-mux refusal.
func TestServeMaster_BlockOrderedFileOnlyThroughThePackager(t *testing.T) {
	blockOrdered := func() *domainlibrary.MediaItem {
		it := onDemandItem()
		it.File.InterleaveBackstepMs = 540_000
		return it
	}
	master := func(h *hlsVODServe, streams []*domainlibrary.MediaStream) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.serveMaster(w, onDemandReq(), "m1", blockOrdered(), streams, noopSpan())
		return w
	}

	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{resources: map[string][]byte{"master.m3u8": []byte("#EXTM3U\nod_playlist.m3u8\n")}}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}
	w := master(h, copyEligibleAV())
	assert.Equal(t, http.StatusOK, w.Code, "the packager's whole presentation")
	assert.Contains(t, w.Body.String(), "od_playlist.m3u8")

	dts := copyEligibleAV()
	dts[1].Codec = "dts"
	w = master(h, dts)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code, "hybrid: ffmpeg would read the audio")
	assert.Equal(t, ErrCodeFileNeedsRemux, w.Header().Get("X-Evey-Error"))

	broken := newCopyTestHandler(t)
	broken.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("mp4: cannot plan")}
	w = master(broken, copyEligibleAV())
	assert.Equal(t, http.StatusServiceUnavailable, w.Code, "the packager fell back: ffmpeg would serve it")

	for _, f := range []string{"master.m3u8", "manifest.mpd", "od_seg00001.m4s", "od_audio1.m3u8", "key"} {
		assert.True(t, blockOrderedServable(f), f)
	}
	for _, f := range []string{"stream_0.m3u8", "stream_0_001.m4s", "audio_0.m3u8", "audio_0_001.m4s", "cc_playlist.m3u8"} {
		assert.False(t, blockOrderedServable(f), f)
	}
}

// A sub-resource rebuilds the plan its master stamped, whatever its own
// request says: a client authenticating by header gets bare sub-resource URIs
// (no ?audioTrack=), and re-deciding from them trimmed to another track,
// built another plan and answered its SourceID with a 410.
func TestServeOnDemandResource_StampedTracksRebuildTheMastersPlan(t *testing.T) {
	w, hgt, lvl, ch := 1920, 1080, 40, 2
	streams := []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "h264", Profile: "High", Width: &w, Height: &hgt, Level: &lvl, Keyframes: []int64{0}},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Channels: &ch, IsDefault: true},
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Channels: &ch, Language: "fre"},
	}
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{sourceID: "s1", resources: map[string][]byte{"playlist.m3u8": []byte("#EXTM3U\nseg1.m4s\n")}}}
	h := &hlsVODServe{onDemand: pkg, onDemandTrackTrim: true, libSvc: &testFakeStreamsGetter{streams: streams}}
	sub := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/od_playlist.m3u8?"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
		rec := httptest.NewRecorder()
		h.serveOnDemandResource(rec, req, "m1", "od_playlist.m3u8", onDemandItem(), streams, noopSpan())
		return rec
	}

	// The master, asked for the French track, packaged it alone and stamped it.
	master := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/master.m3u8?audioTrack=1", nil)
	master = master.WithContext(context.WithValue(master.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	rp := h.planOf(master, "m1", onDemandItem(), streams)
	stamp := planStamp("s1", planKeep(rp, streams))
	require.Equal(t, "s1.1", stamp)

	rec := sub("v=x&src=" + stamp)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, 1, *pkg.lastOpts.KeepAudioTrack, "the stamped track, not the bare request's default")
	assert.Contains(t, rec.Body.String(), "src=s1.1", "the playlist passes the stamp on to its segments")

	// Every track, stamped as such.
	rec = sub("v=x&src=s1.a")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, pkg.lastOpts.KeepAudioTrack)

	// A URI stamped before the stamp named the tracks still re-decides.
	rec = sub("v=x&src=s1")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, pkg.lastOpts.KeepAudioTrack)
	assert.Equal(t, 0, *pkg.lastOpts.KeepAudioTrack, "a bare request re-decides on its own default")
}

func TestPlanStamp_RoundTrip(t *testing.T) {
	two := 2
	for _, tc := range []struct {
		keep *int
		want string
	}{{nil, "abc.a"}, {&two, "abc.2"}} {
		s := planStamp("abc", tc.keep)
		require.Equal(t, tc.want, s)
		r := httptest.NewRequest(http.MethodGet, "/x?src="+s, nil)
		keep, ok := stampedKeep(r)
		require.True(t, ok)
		assert.Equal(t, tc.keep, keep)
	}
	assert.Empty(t, planStamp("", nil), "an unstamped plan stamps nothing")
	for _, q := range []string{"src=abc", "", "src=abc.-1", "src=abc.x"} {
		_, ok := stampedKeep(httptest.NewRequest(http.MethodGet, "/x?"+q, nil))
		assert.False(t, ok, q)
	}
}

// A viewer that left while its plan was being built gets nothing: no fallback
// counted, no ffmpeg master served to a closed connection.
func TestServePackagerMaster_ViewerLeftDuringTheBuildServesNothing(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("mkvgo on-demand: %w", context.Canceled)}
	ctx, cancel := context.WithCancel(onDemandReq().Context())
	req := onDemandReq().WithContext(ctx)
	rp := planFor(t, h, req, onDemandItem(), copyEligibleAV())
	cancel()
	w := httptest.NewRecorder()

	served, fallback := h.servePackagerMaster(w, req, "m1", onDemandItem(), copyEligibleAV(), rp, noopSpan())

	assert.True(t, served, "a viewer that left must not fall through to the ffmpeg path")
	assert.Empty(t, fallback)
	assert.Zero(t, w.Body.Len())

	// The same error while the viewer is still there is a real fallback.
	h.onDemand = &fakeOnDemandPackager{err: fmt.Errorf("mkvgo on-demand: %w", context.Canceled)}
	served, fallback = h.servePackagerMaster(httptest.NewRecorder(), onDemandReq(), "m1", onDemandItem(), copyEligibleAV(), planFor(t, h, onDemandReq(), onDemandItem(), copyEligibleAV()), noopSpan())
	assert.False(t, served)
	assert.Equal(t, fallbackPackagerUnbuildable, fallback)
}

// The profile's channel cap (Admin -> profile -> max audio channels) folds
// the muxed ladder's audio; the rendition the master advertises beside the
// packager's video must fold the same way, and the ceiling must ride the
// rendition URIs so its init and segments are produced at that layout.
func TestAudioRendition_HonoursProfileChannelCap(t *testing.T) {
	h := newCopyTestHandler(t)
	h.onDemand = &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}
	h.profilePrefs = &fakeProfilePrefsGetter{prefs: map[string]string{"max_audio_channels": "2"}}

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264&audioCodecs=aac,ac3&containers=mp4&audioTrack=2", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	streams := multiTrackTrueHDPlusAC3()
	item := onDemandItem()
	item.File.Duration, _ = shared.NewDurationMs(7_200_000)
	rp := planFor(t, h, req, item, streams)
	require.Equal(t, 2, rp.Decision.MaxAudioChannels, "the muxed verdict folds to the profile cap")

	in, err := h.buildManifestInputWith(req, "m1", item, streams, rp)
	require.NoError(t, err)
	assert.Equal(t, 2, in.MaxAudioChannels, "the ceiling baked into every rendition URI")
	require.NotEmpty(t, in.AudioRenditions)
	for _, ar := range in.AudioRenditions {
		assert.LessOrEqual(t, ar.Channels, 2, "rendition %d advertises the folded layout", ar.SourceTrackIdx)
	}
}

// The stored level (153) says nothing of the tier: a High tier stream was
// announced "L153". The hybrid master takes the string the packager read in
// the sample entry it serves.
func TestBuildHybridMaster_HEVCCopyAnnouncesThePlansHighTier(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 60_000_000}}
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	rp := planFor(t, h, req, item, hevcHDRAV())

	master, _, err := h.buildHybridMaster(req, "m1", item, hevcHDRAV(), rp, &fakeOnDemandPlan{videoCodec: "hvc1.2.4.H153.B0"})
	require.NoError(t, err)
	assert.Contains(t, master, `CODECS="hvc1.2.4.H153.B0,`, "the tier is the stream's, as the plan read it")
	assert.NotContains(t, master, "L153")

	// A plan that names no string leaves the one derived from the stored
	// profile and level.
	master, _, err = h.buildHybridMaster(req, "m1", item, hevcHDRAV(), rp, &fakeOnDemandPlan{})
	require.NoError(t, err)
	assert.Contains(t, master, `CODECS="hvc1.2.4.L153.B0,`)

	// The plan's string is taken for an HEVC copy only: a plan naming another
	// family does not rewrite the variant.
	master, _, err = h.buildHybridMaster(req, "m1", item, hevcHDRAV(), rp, &fakeOnDemandPlan{videoCodec: "avc1.640028"})
	require.NoError(t, err)
	assert.Contains(t, master, `CODECS="hvc1.2.4.L153.B0,`)
}

// --- the hybrid master, each audio track on its own engine ---

// vfAACBesideVOTrueHD is a copyable H.264 film with a French AAC track (file
// track 2, the default) and an English TrueHD one (file track 3).
func vfAACBesideVOTrueHD() []*domainlibrary.MediaStream {
	streams := copyEligibleAV()
	two, eight := 2, 8
	t2, t3 := 2, 3
	streams[1] = &domainlibrary.MediaStream{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac", Profile: "LC", Channels: &two, Language: "fre", Title: "VF", IsDefault: true, SourceTrackID: &t2}
	return append(streams, &domainlibrary.MediaStream{StreamType: domainlibrary.StreamTypeAudio, Codec: "truehd", Channels: &eight, Language: "eng", Title: "VO", SourceTrackID: &t3})
}

// perTrackHybridHandler is a handler whose packager publishes the given
// audio renditions (file track number -> codec string) in its plan.
func perTrackHybridHandler(t *testing.T, published map[int]string) (*hlsVODServe, *fakeOnDemandPlan, *domainlibrary.MediaItem) {
	t.Helper()
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true
	h.audio = &audioServe{}
	master := "#EXTM3U\n"
	n := 0
	for _, track := range []int{2, 3, 4} {
		if _, ok := published[track]; !ok {
			continue
		}
		n++
		master += fmt.Sprintf("#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"t%d\",X-MKVGO-TRACK=\"%d\",URI=\"od_audio%d.m3u8\"\n", track, track, n)
	}
	master += "#EXT-X-STREAM-INF:BANDWIDTH=1\nod_playlist.m3u8\n"
	plan := &fakeOnDemandPlan{resources: map[string][]byte{"master.m3u8": []byte(master)}, audioCodecs: published}
	h.onDemand = &fakeOnDemandPackager{plan: plan}
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 4_000_000}}
	return h, plan, item
}

func hybridReq(query string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264&containers=mp4&"+query, nil)
	return req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{},
		&domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
}

func mediaLine(t *testing.T, master, name string) string {
	t.Helper()
	for ln := range strings.SplitSeq(master, "\n") {
		if strings.HasPrefix(ln, "#EXT-X-MEDIA:TYPE=AUDIO") && strings.Contains(ln, `NAME="`+name+`"`) {
			return ln
		}
	}
	t.Fatalf("no audio rendition named %q in:\n%s", name, master)
	return ""
}

// A French AAC beside an English TrueHD: one master lists both languages, the
// AAC on the packager's own playlist (nothing spawned for it), the TrueHD on
// ffmpeg's rendition, converted when a player asks for it. Selecting either
// keeps the same two renditions, so a language switch never needs another
// master.
func TestBuildHybridMaster_AACOnThePackagerBesideTrueHDOnFFmpeg(t *testing.T) {
	h, plan, item := perTrackHybridHandler(t, map[int]string{2: "mp4a.40.2"})
	streams := vfAACBesideVOTrueHD()

	for _, tc := range []struct {
		name     string
		query    string
		selected apptranscoding.Engine
		vfDef    string
		voDef    string
	}{
		{"the AAC selected", "audioCodecs=aac&audioTrack=0", apptranscoding.EngineMkvgo, "DEFAULT=YES", "DEFAULT=NO"},
		{"the TrueHD selected", "audioCodecs=aac&audioTrack=1", apptranscoding.EngineFFmpeg, "DEFAULT=NO", "DEFAULT=YES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := hybridReq(tc.query)
			rp := planFor(t, h, r, item, streams)
			require.True(t, rp.Plan.Delivery.AudioPerTrack, "premise: the plan is the per-track hybrid")
			require.Equal(t, tc.selected, rp.Plan.Delivery.Audio, "premise: the plan names the selected track's engine")

			master, selected, err := h.buildHybridMaster(r, "m1", item, streams, rp, plan)
			require.NoError(t, err)
			assert.Equal(t, tc.selected, selected, "the selected track is listed on the engine the plan named")

			vf, vo := mediaLine(t, master, "VF"), mediaLine(t, master, "VO")
			assert.Contains(t, vf, `URI="od_audio1.m3u8?`, "the AAC is the packager's own playlist")
			assert.Contains(t, vf, `X-MKVGO-TRACK="2"`, "and says which track of the file it is")
			assert.Contains(t, vf, tc.vfDef)
			assert.Contains(t, vo, `URI="audio_1.m3u8?`, "the TrueHD is ffmpeg's rendition")
			assert.NotContains(t, vo, "X-MKVGO-TRACK")
			assert.Contains(t, vo, tc.voDef)
			assert.Contains(t, master, `,mp4a.40.2"`, "both renditions are AAC-LC: one string")
			assert.Contains(t, master, "od_playlist.m3u8", "the video stays the packager's")
		})
	}
}

// What re-encodes or filters the samples takes the track off the packager:
// loudnorm, a resync offset. Its rendition is then ffmpeg's, as before.
func TestBuildHybridMaster_AFilteredTrackStaysOnFFmpeg(t *testing.T) {
	streams := vfAACBesideVOTrueHD()

	t.Run("loudnorm", func(t *testing.T) {
		h, plan, item := perTrackHybridHandler(t, map[int]string{2: "mp4a.40.2"})
		h.audioNormalizeGetter = func(context.Context) bool { return true }
		r := hybridReq("audioCodecs=aac&audioTrack=0")
		rp := planFor(t, h, r, item, streams)
		master, selected, err := h.buildHybridMaster(r, "m1", item, streams, rp, plan)
		require.NoError(t, err)
		assert.Equal(t, apptranscoding.EngineFFmpeg, selected)
		assert.Equal(t, rp.Plan.Delivery.Audio, selected, "the plan knew: no fallback to declare")
		assert.Contains(t, mediaLine(t, master, "VF"), `URI="audio_0.m3u8?`)
	})
	t.Run("resync offset", func(t *testing.T) {
		h, plan, item := perTrackHybridHandler(t, map[int]string{2: "mp4a.40.2"})
		r := hybridReq("audioCodecs=aac&audioTrack=0&audioOffsetMs=200")
		rp := planFor(t, h, r, item, streams)
		master, selected, err := h.buildHybridMaster(r, "m1", item, streams, rp, plan)
		require.NoError(t, err)
		assert.Equal(t, apptranscoding.EngineFFmpeg, selected)
		assert.Equal(t, rp.Plan.Delivery.Audio, selected, "the plan knew: no fallback to declare")
		assert.Contains(t, mediaLine(t, master, "VF"), `URI="audio_0.m3u8?`)
	})
}

// A track the packager's plan does not publish (dropped at build) keeps
// ffmpeg's rendition: the master never names a playlist the plan lacks.
func TestBuildHybridMaster_ATrackThePlanDoesNotPublishStaysOnFFmpeg(t *testing.T) {
	h, plan, item := perTrackHybridHandler(t, map[int]string{})
	streams := vfAACBesideVOTrueHD()
	r := hybridReq("audioCodecs=aac&audioTrack=0")
	rp := planFor(t, h, r, item, streams)
	require.Equal(t, apptranscoding.EngineMkvgo, rp.Plan.Delivery.Audio, "premise: the plan expected the packager")

	master, selected, err := h.buildHybridMaster(r, "m1", item, streams, rp, plan)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.EngineFFmpeg, selected, "served by ffmpeg: the caller declares the fallback")
	assert.Contains(t, mediaLine(t, master, "VF"), `URI="audio_0.m3u8?`)
	assert.NotContains(t, master, "od_audio")
}

// Opus rides the packager only for a client that declared it takes Opus in
// fMP4; the master then announces the string the plan read in the init.
func TestBuildHybridMaster_OpusOnThePackagerForAClientThatDeclaredIt(t *testing.T) {
	streams := vfAACBesideVOTrueHD()
	streams[1].Codec, streams[1].Profile = "opus", ""

	h, plan, item := perTrackHybridHandler(t, map[int]string{2: "opus"})
	r := hybridReq("audioCodecs=aac,opus&audioTrack=0&fmp4AudioPassthrough=opus")
	master, selected, err := h.buildHybridMaster(r, "m1", item, streams, planFor(t, h, r, item, streams), plan)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.EngineMkvgo, selected)
	assert.Contains(t, mediaLine(t, master, "VF"), `URI="od_audio1.m3u8?`)
	assert.Contains(t, master, `,opus,mp4a.40.2"`, "Opus from the packager, AAC from the TrueHD's re-encode")

	r = hybridReq("audioCodecs=aac,opus&audioTrack=0")
	master, selected, err = h.buildHybridMaster(r, "m1", item, streams, planFor(t, h, r, item, streams), plan)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.EngineFFmpeg, selected, "not declared in fMP4: re-encoded by ffmpeg")
	assert.Contains(t, mediaLine(t, master, "VF"), `URI="audio_0.m3u8?`)
	assert.Contains(t, master, `CODECS="avc1.640028,mp4a.40.2"`, "nothing in the group is Opus")
}

// MP3 is not handed to the packager, whatever the client declared: its
// rendition stays ffmpeg's copy, announced as ffmpeg's init carries it.
func TestBuildHybridMaster_MP3StaysOnFFmpeg(t *testing.T) {
	streams := vfAACBesideVOTrueHD()
	streams[1].Codec, streams[1].Profile = "mp3", ""
	h, plan, item := perTrackHybridHandler(t, map[int]string{2: "mp4a.40.34"})
	r := hybridReq("audioCodecs=aac,mp3&audioTrack=0&fmp4AudioPassthrough=mp3")
	master, selected, err := h.buildHybridMaster(r, "m1", item, streams, planFor(t, h, r, item, streams), plan)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.EngineFFmpeg, selected)
	assert.Contains(t, mediaLine(t, master, "VF"), `URI="audio_0.m3u8?`)
	assert.Contains(t, master, "mp4a.6B")
}

// A Dolby Vision profile 7 track over an HDR10 base layer, as stored: HEVC
// Main 10, PQ, keyframes indexed.
func hevcDoViProfile7AV() []*domainlibrary.MediaStream {
	streams := hevcHDRAV()
	p7, bl6, dv := 7, 6, "dolby_vision"
	streams[0].DoViProfile, streams[0].DoViBLCompat, streams[0].HDRType = &p7, &bl6, &dv
	return streams
}

// No other path copies a Dolby Vision profile 7 track, so nothing derives a
// codec string for it: the hybrid master announces the one the plan read in
// the base layer it serves, as plain HDR10.
func TestBuildHybridMaster_DoViBaseLayerAnnouncesThePlansHDR10(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 60_000_000}}
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	streams := hevcDoViProfile7AV()

	master, _, err := h.buildHybridMaster(req, "m1", item, streams, planFor(t, h, req, item, streams), &fakeOnDemandPlan{videoCodec: "hvc1.2.4.H153.B0"})
	require.NoError(t, err)
	assert.Contains(t, master, `CODECS="hvc1.2.4.H153.B0,`)
	assert.Contains(t, master, "VIDEO-RANGE=PQ")
	assert.NotContains(t, master, "SUPPLEMENTAL-CODECS", "nothing of Dolby Vision is announced")
	assert.NotContains(t, master, "dvh")
}

// The wasm-audio master points at the same packager playlist, so it announces
// the same codec: the plan's, and never the H.264 of a transcode nobody runs.
func TestBuildWasmAudioMaster_DoViBaseLayerAnnouncesThePlansHDR10(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 60_000_000}}
	streams := hevcDoViProfile7AV()
	streams[1].Codec = "ac3"
	master := func(query string, plan apptranscoding.OnDemandPlan) string {
		req := httptest.NewRequest(http.MethodGet,
			"/api/v1/media/m1/hls/master.m3u8?wasmAudio=1&videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
		out, err := h.buildWasmAudioMaster(req, "m1", item, streams, planFor(t, h, req, item, streams), true, true, 0, nil, plan)
		require.NoError(t, err)
		return out
	}

	base := master("", &fakeOnDemandPlan{videoCodec: "hvc1.2.4.H153.B0"})
	assert.Contains(t, base, `CODECS="hvc1.2.4.H153.B0`)
	assert.Contains(t, base, "VIDEO-RANGE=PQ")
	assert.NotContains(t, base, "avc1")
}

// The packager is told to serve the base layer from the streams the handler
// already holds - for the master and for every sub-resource alike.
func TestBuildPlanWith_AsksForTheDoViBaseLayerFromTheStoredStreams(t *testing.T) {
	h := newCopyTestHandler(t)
	pkg := &fakeOnDemandPackager{plan: &fakeOnDemandPlan{}}
	h.onDemand = pkg
	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur}}

	_, err = h.buildPlanWith(onDemandReq(), "m1", item, hevcDoViProfile7AV(), nil)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.OnDemandDolbyVisionBaseLayer, pkg.lastOpts.DolbyVision)

	_, err = h.buildPlanWith(onDemandReq(), "m1", item, hevcHDRAV(), nil)
	require.NoError(t, err)
	assert.Equal(t, apptranscoding.OnDemandDolbyVisionKeep, pkg.lastOpts.DolbyVision, "a plain HDR10 track is packaged as stored")
}

// Which conversion a profile 7 track gets is the master's to choose from the
// client's declaration, and a sub-resource's to repeat from its stamp: the
// declaration is not asked again under a stamped URL.
func TestPlanDolbyVision_MasterDecidesSubResourceRepeats(t *testing.T) {
	p7, hdr10 := hevcDoViProfile7AV(), hevcHDRAV()
	for _, tc := range []struct {
		name, query string
		streams     []*domainlibrary.MediaStream
		want        apptranscoding.OnDemandDolbyVision
	}{
		{"master, HDR client", "hdr=1", p7, apptranscoding.OnDemandDolbyVisionBaseLayer},
		{"master, Dolby Vision client", "hdr=1&dv=1", p7, apptranscoding.OnDemandDolbyVisionProfile81},
		{"master, Dolby Vision declared without HDR", "dv=1", p7, apptranscoding.OnDemandDolbyVisionBaseLayer},
		{"sub-resource of a profile 8.1 plan, declaration lost", "src=abc.a.p8", p7, apptranscoding.OnDemandDolbyVisionProfile81},
		{"sub-resource of a base layer plan, declaration present", "src=abc.2&hdr=1&dv=1", p7, apptranscoding.OnDemandDolbyVisionBaseLayer},
		{"a plain HDR10 source is never converted", "hdr=1&dv=1&src=abc.a.p8", hdr10, apptranscoding.OnDemandDolbyVisionKeep},
	} {
		r := httptest.NewRequest(http.MethodGet, "/x?"+tc.query, nil)
		assert.Equal(t, tc.want, planDolbyVision(r, tc.streams), tc.name)
	}
}

// A plan that serves profile 8.1 marks its stamp, and the mark does not hide
// the audio track the stamp names.
func TestStampOfPlan_MarksAProfile81Plan(t *testing.T) {
	two := 2
	plain := &fakeOnDemandPlan{sourceID: "abc"}
	stored := &fakeOnDemandPlan{sourceID: "abc", supplemental: "dvh1.08.06/db1p"}
	p81 := &fakeOnDemandPlan{sourceID: "abc", supplemental: "dvh1.08.06/db1p", profile81: true}
	assert.Equal(t, "abc.a", stampOfPlan(plain, nil))
	assert.Equal(t, "abc.a", stampOfPlan(stored, nil), "a track stored as profile 8.1 is no conversion")
	assert.Equal(t, "abc.a.p8", stampOfPlan(p81, nil))
	assert.Equal(t, "abc.2.p8", stampOfPlan(p81, &two))
	assert.Empty(t, stampOfPlan(&fakeOnDemandPlan{profile81: true}, nil), "an unstamped plan stamps nothing")

	keep, ok := stampedKeep(httptest.NewRequest(http.MethodGet, "/x?src=abc.2.p8", nil))
	require.True(t, ok)
	require.NotNil(t, keep)
	assert.Equal(t, 2, *keep)
	keep, ok = stampedKeep(httptest.NewRequest(http.MethodGet, "/x?src=abc.a.p8", nil))
	require.True(t, ok)
	assert.Nil(t, keep)
}

// A profile 8.1 plan is announced as the HDR10 stream it still is, with the
// Dolby Vision it carries beside it, and every child URI keeps the
// declaration that chose it.
func TestBuildHybridMaster_DoViProfile81AnnouncesItBesideHDR10(t *testing.T) {
	h := newCopyTestHandler(t)
	h.manifestGen = apptranscoding.NewManifestGenerator()
	h.audioRenditionEnabled = true

	dur, err := shared.NewDurationMs(60000)
	require.NoError(t, err)
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m.mkv", Size: 1 << 20, Duration: dur, Bitrate: 60_000_000}}
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1&dv=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), httpClaimsCtxKey{}, &domainuser.Claims{UserID: "u1", ProfileID: "p1"}))
	streams := hevcDoViProfile7AV()

	plan := &fakeOnDemandPlan{videoCodec: "hvc1.2.4.H153.B0", supplemental: "dvh1.08.06/db1p", profile81: true}
	master, _, err := h.buildHybridMaster(req, "m1", item, streams, planFor(t, h, req, item, streams), plan)
	require.NoError(t, err)
	assert.Contains(t, master, `CODECS="hvc1.2.4.H153.B0,`)
	assert.Contains(t, master, "VIDEO-RANGE=PQ")
	assert.Contains(t, master, `SUPPLEMENTAL-CODECS="dvh1.08.06/db1p"`)
	assert.Contains(t, master, "dv=1")

	// The same plan under a master asked without the declaration names nothing
	// of it: what the stream carries is said to the client that asked for it.
	plainReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/media/m1/hls/master.m3u8?videoCodecs=h264,hevc&audioCodecs=aac&containers=mp4&hdr=1", nil)
	plainReq = plainReq.WithContext(req.Context())
	master, _, err = h.buildHybridMaster(plainReq, "m1", item, streams, planFor(t, h, plainReq, item, streams), plan)
	require.NoError(t, err)
	assert.NotContains(t, master, "SUPPLEMENTAL-CODECS")
}
