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
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
)

// recordedQoEDecision serves one master through recordQoEDecision and returns
// what reached the session.
func recordedQoEDecision(t *testing.T, rp *requestPlan, ffmpegPath bool) domainqoe.Decision {
	t.Helper()
	got := make(chan domainqoe.Decision, 1)
	h := &hlsVODServe{qoeDecision: func(_ context.Context, _, _ string, d domainqoe.Decision) { got <- d }}
	req := withHTTPClaims(httptest.NewRequest(http.MethodGet, "/api/v1/media/m1/hls/v2/master.m3u8", nil), testClaims(false))
	h.recordQoEDecision(req, "m1", nil, rp, ffmpegPath)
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
