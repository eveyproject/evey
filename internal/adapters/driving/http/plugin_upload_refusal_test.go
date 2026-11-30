package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	"github.com/eveyproject/evey/internal/domain/plugin"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// An uploaded archive the installer refuses for what it IS (a broken
// manifest) is the admin's problem: 400 with the reason, the way a blocked
// one already answers 403 with its issues. Only a real fault is a 500.
func TestPluginUpload_RefusalIs400WithReason(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	gen := auth.NewJWTGenerator(key, time.Minute)
	adminToken, _ := gen.GenerateAccessToken(domainuser.Claims{UserID: "a1", IsAdmin: true})

	post := func(installErr error) *httptest.ResponseRecorder {
		t.Helper()
		mux := http.NewServeMux()
		registerPluginUploadRoute(mux, gen, &stubPluginManager{installErr: installErr}, ratelimit.New(100))
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, err := mw.CreateFormFile("plugin", "p.zip")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("zip"))
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/plugins/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+adminToken)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	w := post(fmt.Errorf("invalid manifest: %w: name is required", appplugin.ErrInvalidManifest))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "name is required") {
		t.Errorf("invalid manifest: %d %s", w.Code, w.Body.String())
	}
	w = post(errors.New("write plugin dir: disk full"))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "disk full") {
		t.Errorf("a server fault stays a sanitized 500: %d %s", w.Code, w.Body.String())
	}
	w = post(&appplugin.PluginBlockedError{Issues: []string{"[CRITICAL] eval"}, Categories: []string{"dynamic-eval"}})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "dynamic-eval") {
		t.Errorf("blocked: %d %s", w.Code, w.Body.String())
	}
}

// An archive that is not newer than the installed plugin is a 409 the admin
// UI can say in its language (a stable code and both versions), never the
// generic 500. A newer one installs as before.
func TestPluginUpload_VersionNotNewerIs409WithCode(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	gen := auth.NewJWTGenerator(key, time.Minute)
	adminToken, _ := gen.GenerateAccessToken(domainuser.Claims{UserID: "a1", IsAdmin: true})

	post := func(svc *stubPluginManager) *httptest.ResponseRecorder {
		t.Helper()
		mux := http.NewServeMux()
		registerPluginUploadRoute(mux, gen, svc, ratelimit.New(100))
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, err := mw.CreateFormFile("plugin", "p.zip")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("zip"))
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/plugins/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+adminToken)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	decode := func(w *httptest.ResponseRecorder) map[string]string {
		t.Helper()
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not a JSON object of strings: %v: %s", err, w.Body.String())
		}
		return body
	}

	cases := []struct {
		name, installed, uploaded, code string
	}{
		{"same version", "1.0.0", "1.0.0", "plugin_version_installed"},
		{"lower version", "1.0.0", "0.9.0", "plugin_version_older"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Wrapped, as the installer may hand it up.
			err := fmt.Errorf("install: %w", &appplugin.VersionNotNewerError{Installed: tc.installed, Candidate: tc.uploaded})
			w := post(&stubPluginManager{installErr: err})
			if w.Code != http.StatusConflict {
				t.Fatalf("status = %d, want 409: %s", w.Code, w.Body.String())
			}
			body := decode(w)
			if body["code"] != tc.code || body["installed_version"] != tc.installed || body["uploaded_version"] != tc.uploaded {
				t.Errorf("body = %v", body)
			}
			if body["message"] == "" {
				t.Error("the refusal keeps a readable message")
			}
		})
	}

	t.Run("higher version", func(t *testing.T) {
		w := post(&stubPluginManager{installResult: &plugin.Plugin{ID: "plg-1", Name: "p", Version: "1.1.0"}})
		if w.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201: %s", w.Code, w.Body.String())
		}
	})
}
