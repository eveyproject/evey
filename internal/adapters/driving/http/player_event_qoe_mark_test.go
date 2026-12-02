package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
)

type recordedMark struct {
	profileID, mediaID, sessionID string
	mark                          domainqoe.Mark
}

func postQoEMark(t *testing.T, body string, claims *domainuser.Claims, rec *[]recordedMark) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var logs bytes.Buffer
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(body))
	req.SetPathValue("id", "media-1")
	if claims != nil {
		req = withHTTPClaims(req, claims)
	}
	w := httptest.NewRecorder()
	playerEventHandler(slog.New(slog.NewJSONHandler(&logs, nil)), WithPlayerEventQoEMarks(
		func(_ context.Context, profileID, mediaID, sessionID string, m domainqoe.Mark) bool {
			*rec = append(*rec, recordedMark{profileID, mediaID, sessionID, m})
			return true
		}))(w, req)
	return w, logs.String()
}

func TestPlayerEvent_QoEMarksReachTheSessionNotTheLogs(t *testing.T) {
	var got []recordedMark
	claims := &domainuser.Claims{UserID: "u1", ProfileID: "prof-1"}
	w, logs := postQoEMark(t, `{"type":"qoe_stall","sessionId":"ps-0a1b","durationMs":2350,"posSec":61.5}`, claims, &got)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (%s)", w.Code, w.Body.String())
	}
	w, _ = postQoEMark(t, `{"type":"qoe_startup","sessionId":"ps-0a1b","durationMs":840}`, claims, &got)
	if w.Code != http.StatusNoContent {
		t.Fatalf("startup status = %d", w.Code)
	}
	if len(got) != 2 {
		t.Fatalf("recorded %d marks, want 2", len(got))
	}
	stall := got[0]
	if stall.profileID != "prof-1" || stall.mediaID != "media-1" || stall.sessionID != "ps-0a1b" {
		t.Fatalf("stall identity = %+v", stall)
	}
	if stall.mark.Kind != domainqoe.MarkStall || stall.mark.DurationMs != 2350 || stall.mark.PositionMs != 61500 {
		t.Fatalf("stall mark = %+v", stall.mark)
	}
	if got[1].mark.Kind != domainqoe.MarkStartup || got[1].mark.DurationMs != 840 {
		t.Fatalf("startup mark = %+v", got[1].mark)
	}
	if logs != "" {
		t.Fatalf("a mark must not be logged, got %s", logs)
	}
}

func TestPlayerEvent_QoEMarkRefusesWhatIsNotAMark(t *testing.T) {
	claims := &domainuser.Claims{UserID: "u1", ProfileID: "prof-1"}
	for name, body := range map[string]string{
		"no session":        `{"type":"qoe_stall","durationMs":100}`,
		"odd session id":    `{"type":"qoe_stall","sessionId":"ps-1'; drop","durationMs":100}`,
		"long session id":   `{"type":"qoe_stall","sessionId":"` + strings.Repeat("a", 65) + `","durationMs":100}`,
		"negative duration": `{"type":"qoe_stall","sessionId":"ps-1","durationMs":-1}`,
		"over an hour":      `{"type":"qoe_stall","sessionId":"ps-1","durationMs":3600001}`,
		"negative position": `{"type":"qoe_startup","sessionId":"ps-1","durationMs":10,"posSec":-3}`,
		"absurd position":   `{"type":"qoe_stall","sessionId":"ps-1","durationMs":500,"posSec":1e12}`,
		"under the floor":   `{"type":"qoe_stall","sessionId":"ps-1","durationMs":99}`,
		"fatal, no code":    `{"type":"qoe_fatal","sessionId":"ps-1","posSec":12}`,
		"fatal, free text":  `{"type":"qoe_fatal","sessionId":"ps-1","errorCode":"GET https://host/seg.m4s failed"}`,
		"fatal, long code":  `{"type":"qoe_fatal","sessionId":"ps-1","errorCode":"` + strings.Repeat("a", 49) + `"}`,
		"fatal, over 1 h":   `{"type":"qoe_fatal","sessionId":"ps-1","errorCode":"hls:fragLoadError","durationMs":3600001}`,
		"code on a stall":   `{"type":"qoe_stall","sessionId":"ps-1","durationMs":500,"errorCode":"hls:x"}`,
	} {
		var got []recordedMark
		w, _ := postQoEMark(t, body, claims, &got)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, w.Code)
		}
		if len(got) != 0 {
			t.Errorf("%s: recorded %d marks", name, len(got))
		}
	}
}

// Without a profile there is no session to write on: accepted, dropped.
func TestPlayerEvent_QoEMarkWithoutProfileIsDropped(t *testing.T) {
	var got []recordedMark
	w, _ := postQoEMark(t, `{"type":"qoe_stall","sessionId":"ps-1","durationMs":100}`, &domainuser.Claims{UserID: "u1"}, &got)
	if w.Code != http.StatusNoContent || len(got) != 0 {
		t.Fatalf("status = %d, marks = %d; want 204 and none", w.Code, len(got))
	}
}

// A fatal mark carries its short code, its position and the wait it ended,
// with no floor on that wait (a player may give up while playing).
func TestPlayerEvent_QoEFatalMarkIsRecordedWithItsCode(t *testing.T) {
	var got []recordedMark
	claims := &domainuser.Claims{UserID: "u1", ProfileID: "prof-1"}
	w, logs := postQoEMark(t, `{"type":"qoe_fatal","sessionId":"ps-0a1b","errorCode":"hls:http_404","durationMs":7400,"posSec":95.9}`, claims, &got)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (%s)", w.Code, w.Body.String())
	}
	w, _ = postQoEMark(t, `{"type":"qoe_fatal","sessionId":"ps-0a1b","errorCode":"ERROR_CODE_DECODING_FAILED","posSec":3}`, claims, &got)
	if w.Code != http.StatusNoContent {
		t.Fatalf("second fatal status = %d", w.Code)
	}
	if len(got) != 2 {
		t.Fatalf("recorded %d marks, want 2", len(got))
	}
	m := got[0].mark
	if got[0].sessionID != "ps-0a1b" || m.Kind != domainqoe.MarkFatal || m.Code != "hls:http_404" || m.DurationMs != 7400 || m.PositionMs != 95900 {
		t.Fatalf("fatal mark = %+v", got[0])
	}
	if got[1].mark.Code != "ERROR_CODE_DECODING_FAILED" || got[1].mark.DurationMs != 0 {
		t.Fatalf("second fatal mark = %+v", got[1].mark)
	}
	if logs != "" {
		t.Fatalf("a mark must not be logged, got %s", logs)
	}
}
