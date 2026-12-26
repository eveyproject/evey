package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
)

// recordedQoEDecision serves one master through recordQoEDecision and returns
// what reached the session.
func recordedQoEDecision(t *testing.T, rp *requestPlan, ffmpegPath bool) domainqoe.Decision {
	t.Helper()
	req := withHTTPClaims(httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/v2/master.m3u8", nil), testClaims(false))
	return recordedQoEDecisionOf(t, &hlsVODServe{}, req, nil, nil, rp, ffmpegPath)
}

func recordedQoEDecisionOf(t *testing.T, h *hlsVODServe, req *http.Request, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan, ffmpegPath bool) domainqoe.Decision {
	t.Helper()
	got := make(chan domainqoe.Decision, 1)
	h.qoeDecision = func(_ context.Context, _, _ string, d domainqoe.Decision) { got <- d }
	h.recordQoEDecision(req, "m1", item, streams, rp, ffmpegPath)
	select {
	case d := <-got:
		return d
	case <-time.After(3 * time.Second):
		t.Fatal("no decision recorded")
		return domainqoe.Decision{}
	}
}

// The decision may say "copy" for the audio while the ffmpeg ladder re-encodes
// it (several rungs muxed, a codec the client cannot declare, loudness
// normalization): the session must report what the bytes are, as the video
// already does from the copy rung bit.
func TestRecordQoEDecision_FFmpegAudioReencodedIsNotReportedAsCopy(t *testing.T) {
	rp := &requestPlan{
		Decision: domaintranscoding.PlaybackDecision{VideoDecision: "transcode", AudioDecision: "copy"},
		FP:       apptranscoding.DecisionFingerprint{AudioCopy: false},
	}
	d := recordedQoEDecision(t, rp, true)
	assert.Equal(t, "transcode", d.Audio)
}

// The symmetric case: an audio the ffmpeg ladder really copies stays "copy".
func TestRecordQoEDecision_FFmpegAudioCopiedStaysCopy(t *testing.T) {
	rp := &requestPlan{
		Decision: domaintranscoding.PlaybackDecision{VideoDecision: "copy", AudioDecision: "copy"},
		FP:       apptranscoding.DecisionFingerprint{AudioCopy: true},
		IsCopy:   true,
	}
	d := recordedQoEDecision(t, rp, true)
	require.Equal(t, "copy", d.Video)
	assert.Equal(t, "copy", d.Audio)
}

// An audio served as its own rendition follows the rendition's verdict, never
// the muxed ladder's: a transcoded picture over a copied AAC track, and the
// same track re-encoded the moment loudness normalization filters it, on the
// ffmpeg ladder and beside the packager's copied picture alike.
func TestRecordQoEDecision_AudioRenditionVerdictIsTheRenditionsOwn(t *testing.T) {
	item := episode("m1", "s1")
	for _, tc := range []struct {
		name       string
		video      string
		normalize  bool
		ffmpegPath bool
		want       string
	}{
		{"ladder, copied rendition", "transcode", false, true, "copy"},
		{"ladder, normalized rendition", "transcode", true, true, "transcode"},
		{"packager picture, copied rendition", "copy", false, false, "copy"},
		{"packager picture, normalized rendition", "copy", true, false, "transcode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newCopyTestHandler(t)
			h.audioRenditionEnabled = true
			h.frameRateProbe = func(context.Context, string) float64 { return 24 }
			h.encoderReorderProbe = func(context.Context, string, string, string, []string) (int, bool) { return 2, true }
			h.audioNormalizeGetter = func(context.Context) bool { return tc.normalize }
			rp := &requestPlan{
				Decision: domaintranscoding.PlaybackDecision{VideoDecision: tc.video, AudioDecision: "copy"},
				Plan: apptranscoding.PlaybackPlan{Delivery: apptranscoding.DeliveryStrategy{
					Video: apptranscoding.EngineMkvgo, Audio: apptranscoding.EngineFFmpeg, AudioPerTrack: true,
				}},
			}
			streams := copyEligibleAV()
			streams[1].Profile = "LC"
			d := recordedQoEDecisionOf(t, h, concatReq(""), item, streams, rp, tc.ffmpegPath)
			assert.Equal(t, "ffmpeg", d.AudioEngine)
			assert.Equal(t, tc.want, d.Audio)
		})
	}
}
