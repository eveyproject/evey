package httpapi

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

type recordingPluginLogger struct {
	mu    sync.Mutex
	ids   []string
	lines []string
}

func (l *recordingPluginLogger) WriteLog(pluginID, line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ids = append(l.ids, pluginID)
	l.lines = append(l.lines, line)
}

const validReportBody = `{"kind":"budget","surface":"tv","slot":"home.top","version":"1.1.0","state":"throttled","fps":50,"budgetFps":6,"scriptPct":3,"budgetScriptPct":10,"action":"steps","windowSec":5}`

func newClientReportMux(t *testing.T) (*http.ServeMux, *recordingPluginLogger, string) {
	t.Helper()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	gen := auth.NewJWTGenerator(key, time.Minute)
	token, _ := gen.GenerateAccessToken(domainuser.Claims{UserID: "user-1"})
	repo := pluginfakes.NewFakePluginRepository()
	if err := repo.Create(t.Context(), runningPlugin()); err != nil {
		t.Fatal(err)
	}
	plog := &recordingPluginLogger{}
	limiter := ratelimit.NewWithBurst(100, 100.0)
	t.Cleanup(limiter.Stop)
	mux := http.NewServeMux()
	registerPluginClientReportRoute(mux, gen, repo, plog, limiter)
	return mux, plog, token
}

func postReport(mux *http.ServeMux, id, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/"+id+"/client-report", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestPluginClientReport_ValidWritesLine(t *testing.T) {
	cases := []struct {
		name, state, wantLine string
	}{
		{"throttled", "throttled", "[WARN] client budget: surface=tv slot=home.top version=1.1.0 state=throttled fps=50 budget=6 script=3% budgetScript=10% action=steps window=5s user=user-1"},
		{"frozen", "frozen", "[WARN] client budget: surface=tv slot=home.top version=1.1.0 state=frozen fps=50 budget=6 script=3% budgetScript=10% action=steps window=5s user=user-1"},
		{"ok", "ok", "[INFO] client budget: surface=tv slot=home.top version=1.1.0 state=ok fps=50 budget=6 script=3% budgetScript=10% action=steps window=5s user=user-1"},
	}
	t.Run("no version", func(t *testing.T) {
		mux, plog, token := newClientReportMux(t)
		w := postReport(mux, "weather-1", token, strings.Replace(validReportBody, `"1.1.0"`, `""`, 1))
		if w.Code != http.StatusNoContent || len(plog.lines) != 1 || !strings.Contains(plog.lines[0], " version= state=") {
			t.Fatalf("want 204 and a line with an empty version, got %d %q", w.Code, plog.lines)
		}
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux, plog, token := newClientReportMux(t)
			body := strings.Replace(validReportBody, `"throttled"`, `"`+tc.state+`"`, 1)
			w := postReport(mux, "weather-1", token, body)
			if w.Code != http.StatusNoContent {
				t.Fatalf("want 204, got %d: %s", w.Code, w.Body.String())
			}
			if len(plog.lines) != 1 || plog.ids[0] != "weather-1" || plog.lines[0] != tc.wantLine {
				t.Fatalf("unexpected log: ids=%v lines=%q", plog.ids, plog.lines)
			}
		})
	}
}

func TestPluginClientReport_Invalid400(t *testing.T) {
	rep := func(old, new string) string { return strings.Replace(validReportBody, old, new, 1) }
	cases := map[string]string{
		"not json":         "nope",
		"empty":            "{}",
		"kind":             rep(`"kind":"budget"`, `"kind":"other"`),
		"surface":          rep(`"surface":"tv"`, `"surface":"fridge"`),
		"slot charset":     rep(`home.top`, `Home Top`),
		"slot empty":       rep(`home.top`, ``),
		"slot long":        rep(`home.top`, strings.Repeat("a", 65)),
		"version charset":  rep(`1.1.0`, `1.1 0`),
		"version long":     rep(`1.1.0`, strings.Repeat("1", 33)),
		"state":            rep(`"throttled"`, `"slow"`),
		"action":           rep(`"steps"`, `"kill"`),
		"fps high":         rep(`"fps":50`, `"fps":241`),
		"fps negative":     rep(`"fps":50`, `"fps":-1`),
		"fps missing":      rep(`"fps":50,`, ``),
		"budgetFps high":   rep(`"budgetFps":6`, `"budgetFps":999`),
		"scriptPct high":   rep(`"scriptPct":3`, `"scriptPct":101`),
		"budgetScript neg": rep(`"budgetScriptPct":10`, `"budgetScriptPct":-5`),
		"window zero":      rep(`"windowSec":5`, `"windowSec":0`),
		"window high":      rep(`"windowSec":5`, `"windowSec":601`),
		"fps string":       rep(`"fps":50`, `"fps":"50"`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			mux, plog, token := newClientReportMux(t)
			w := postReport(mux, "weather-1", token, body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d", w.Code)
			}
			if len(plog.lines) != 0 {
				t.Fatalf("nothing must be logged, got %q", plog.lines)
			}
		})
	}
}

func TestPluginClientReport_UnknownPlugin404(t *testing.T) {
	mux, plog, token := newClientReportMux(t)
	w := postReport(mux, "ghost-1", token, validReportBody)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", w.Code)
	}
	if len(plog.lines) != 0 {
		t.Fatalf("nothing must be logged, got %q", plog.lines)
	}
}

func TestPluginClientReport_OversizeBody(t *testing.T) {
	mux, plog, token := newClientReportMux(t)
	big := validReportBody[:len(validReportBody)-1] + `,"pad":"` + strings.Repeat("x", 4096) + `"}`
	w := postReport(mux, "weather-1", token, big)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", w.Code)
	}
	if len(plog.lines) != 0 {
		t.Fatalf("nothing must be logged, got %q", plog.lines)
	}
}

func TestPluginClientReport_NoAuth401(t *testing.T) {
	mux, plog, _ := newClientReportMux(t)
	w := postReport(mux, "weather-1", "", validReportBody)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", w.Code)
	}
	if len(plog.lines) != 0 {
		t.Fatalf("nothing must be logged, got %q", plog.lines)
	}
}

// A plugin page's engine dying next to the app is the only trace a widget
// that took the television's memory leaves: it reaches the plugin's log.
func TestPluginClientReport_RendererGone(t *testing.T) {
	mux, plog, token := newClientReportMux(t)
	w := postReport(mux, "weather-1", token, `{"kind":"renderer_gone","surface":"tv","slot":"home.section","version":"1.1.0","didCrash":false}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("want 204, got %d: %s", w.Code, w.Body.String())
	}
	want := "[WARN] client renderer gone: surface=tv slot=home.section version=1.1.0 cause=killed by the system user=user-1"
	if len(plog.lines) != 1 || plog.lines[0] != want {
		t.Fatalf("unexpected log: %q", plog.lines)
	}

	for name, body := range map[string]string{
		"no cause":     `{"kind":"renderer_gone","surface":"tv","slot":"home.section","version":"1.1.0"}`,
		"bad surface":  `{"kind":"renderer_gone","surface":"fridge","slot":"home.section","version":"1.1.0","didCrash":true}`,
		"unknown kind": `{"kind":"renderer_lost","surface":"tv","slot":"home.section","version":"1.1.0","didCrash":true}`,
	} {
		if got := postReport(mux, "weather-1", token, body).Code; got != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", name, got)
		}
	}
}

const validUIReportBody = `{"kind":"ui","surface":"tv","version":"1.2.0","ui":"native","reason":"tv","jsVersion":"0.2.14+74e2080c"}`

func TestPluginClientReport_UIChoiceWritesLine(t *testing.T) {
	mux, plog, token := newClientReportMux(t)
	w := postReport(mux, "weather-1", token, validUIReportBody)
	if w.Code != http.StatusNoContent {
		t.Fatalf("want 204, got %d: %s", w.Code, w.Body.String())
	}
	want := "[INFO] client ui: surface=tv version=1.2.0 ui=native reason=tv js=0.2.14+74e2080c user=user-1"
	if len(plog.lines) != 1 || plog.ids[0] != "weather-1" || plog.lines[0] != want {
		t.Fatalf("unexpected log: ids=%v lines=%q", plog.ids, plog.lines)
	}
}

func TestPluginClientReport_UIChoiceInvalid400(t *testing.T) {
	rep := func(old, new string) string { return strings.Replace(validUIReportBody, old, new, 1) }
	cases := map[string]string{
		"surface":    rep(`"surface":"tv"`, `"surface":"fridge"`),
		"ui":         rep(`"ui":"native"`, `"ui":"both"`),
		"ui missing": rep(`"ui":"native",`, ``),
		"reason":     rep(`"reason":"tv"`, `"reason":"because"`),
		"js charset": rep(`0.2.14+74e2080c`, `0.2.14 74e2`),
		"js long":    rep(`0.2.14+74e2080c`, strings.Repeat("a", 65)),
		"version":    rep(`1.2.0`, `1.2 0`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			mux, plog, token := newClientReportMux(t)
			if w := postReport(mux, "weather-1", token, body); w.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d", w.Code)
			}
			if len(plog.lines) != 0 {
				t.Fatalf("an invalid report reached the log: %q", plog.lines)
			}
		})
	}
}
