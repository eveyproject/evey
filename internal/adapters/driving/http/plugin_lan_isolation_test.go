package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appactivity "github.com/eveyproject/evey/internal/app/activity"
	"github.com/eveyproject/evey/internal/domain/activity"
	activityfakes "github.com/eveyproject/evey/internal/domain/activity/fakes"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// A LAN grant lives in its own table, written by the admin alone: nothing of
// it may reach the public plugin list (any signed-in user reads it) nor the
// frame's connect-src (the plugin's browser code would reach the server
// directly, key-less, around the broker).
var lanGrantForIsolation = domainplugin.LanDestination{
	PluginID: "weather-1", Scheme: "https", Host: "jellyfin.home.lan", Port: 8920,
	PinnedIP: "192.168.1.20", CertSHA256: strings.Repeat("ab", 32),
	InjectMode: domainplugin.LanInjectHeader, InjectName: "X-Emby-Token", Secret: "lan-secret-value",
}

func lanLeaks(s string) []string {
	var out []string
	d := lanGrantForIsolation
	for _, needle := range []string{d.Host, d.PinnedIP, d.CertSHA256, d.InjectName, d.Secret, "8920"} {
		if strings.Contains(s, needle) {
			out = append(out, needle)
		}
	}
	return out
}

func TestLanDestination_AbsentFromPublicPluginList(t *testing.T) {
	repo := pluginfakes.NewFakePluginRepository()
	p := runningPlugin()
	p.Permissions = []string{domainplugin.PermissionNetworkLAN}
	if err := repo.Create(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	mux, adminToken, userToken := newPluginPublicTestMux(t, repo)
	for _, tok := range []string{userToken, adminToken} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/plugins", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		if leaks := lanLeaks(w.Body.String()); len(leaks) > 0 {
			t.Fatalf("public list carries the LAN grant: %v", leaks)
		}
		var resp struct {
			Plugins []struct {
				ExternalFetch []string `json:"externalFetch"`
			} `json:"plugins"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		// The frame's connect-src is built from that list: nothing LAN in it.
		connect := strings.Join(resp.Plugins[0].ExternalFetch, ",")
		if leaks := lanLeaks(pluginFramePolicy(connect)); len(leaks) > 0 {
			t.Fatalf("frame CSP carries the LAN grant: %v", leaks)
		}
	}
}

// Even a parent passing the LAN address itself cannot open it in the frame:
// connect-src takes DNS names of the external_fetch grammar only, no IP.
func TestLanDestination_FrameCSPRefusesTheLanAddress(t *testing.T) {
	policy := pluginFramePolicy("192.168.1.20,https://192.168.1.20:8920,172.17.0.1")
	if strings.Contains(policy, "192.168.1.20") || strings.Contains(policy, "172.17.0.1") {
		t.Fatalf("an IP reached connect-src: %s", policy)
	}
	if !strings.Contains(policy, "connect-src 'none'") {
		t.Fatalf("policy = %s", policy)
	}
}

// listedPlugins is the installed list the upload route reads before installing.
type listedPlugins []*domainplugin.Plugin

func (l listedPlugins) List(context.Context) ([]*domainplugin.Plugin, error) { return l, nil }

func TestPluginUpload_InstallAndUpdateAreAudited(t *testing.T) {
	cases := []struct {
		name      string
		installed listedPlugins
		action    string
	}{
		{"first install", nil, "install_plugin"},
		{"another plugin installed", listedPlugins{{ID: "plg-other"}}, "install_plugin"},
		{"same plugin already installed", listedPlugins{{ID: "plg-up"}}, "update_plugin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, _ := rsa.GenerateKey(rand.Reader, 2048)
			gen := auth.NewJWTGenerator(key, time.Minute)
			adminToken, _ := gen.GenerateAccessToken(domainuser.Claims{UserID: "a1", IsAdmin: true})
			audit := activityfakes.NewFakeAuditLogRepository()
			act := appactivity.NewCommandService(activityfakes.NewFakeLoginHistoryRepository(), activityfakes.NewFakeServerMetricRepository(), audit, sharedfakes.NewFakeEventBus())
			mux := http.NewServeMux()
			registerPluginUploadRouteAudited(mux, gen, &stubPluginManager{installResult: &domainplugin.Plugin{
				ID: "plg-up", Name: "uploaded", Version: "2.0.0", Permissions: []string{"network.lan"},
			}}, ratelimit.New(100), act, tc.installed)

			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			part, _ := mw.CreateFormFile("plugin", "p.zip")
			_, _ = part.Write([]byte("zip"))
			_ = mw.Close()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/plugins/upload", &buf)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			req.Header.Set("Authorization", "Bearer "+adminToken)
			req.RemoteAddr = "192.0.2.7:51234"
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != http.StatusCreated {
				t.Fatalf("status %d %s", w.Code, w.Body.String())
			}
			got, err := audit.List(context.Background(), activity.AuditLogFilter{Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Action != tc.action || got[0].UserID != "a1" || got[0].ResourceID == nil || *got[0].ResourceID != "plg-up" || got[0].Details["version"] != "2.0.0" {
				t.Fatalf("audit entries %+v", got)
			}
			if got[0].ClientIP == nil || *got[0].ClientIP != "192.0.2.7" {
				t.Fatalf("client ip %v, want the address without its port", got[0].ClientIP)
			}
		})
	}
}
