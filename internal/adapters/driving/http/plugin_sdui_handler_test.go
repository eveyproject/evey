package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/sdui"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// stubSduiRenderer records what the routes ask and answers what the test set.
type stubSduiRenderer struct {
	doc     sdui.Document
	err     error
	renders []appplugin.SduiRequest
	invokes []appplugin.SduiAction
}

func (s *stubSduiRenderer) Render(_ context.Context, req appplugin.SduiRequest) (sdui.Document, error) {
	s.renders = append(s.renders, req)
	return s.doc, s.err
}

func (s *stubSduiRenderer) Invoke(_ context.Context, req appplugin.SduiRequest, action appplugin.SduiAction) (sdui.Document, error) {
	s.renders = append(s.renders, req)
	s.invokes = append(s.invokes, action)
	return s.doc, s.err
}

func newPluginSduiTestMux(t *testing.T, renderer PluginSduiRenderer, limiter *ratelimit.Limiter) (*http.ServeMux, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	gen := auth.NewJWTGenerator(key, time.Minute)
	token, err := gen.GenerateAccessToken(domainuser.Claims{UserID: "user-1", ProfileID: "profile-1", Locale: "fr"})
	require.NoError(t, err)
	if limiter == nil {
		limiter = ratelimit.NewWithBurst(1000, 1000)
		t.Cleanup(limiter.Stop)
	}
	mux := http.NewServeMux()
	registerPluginSduiRoutes(mux, gen, renderer, limiter)
	return mux, token
}

func sduiCall(mux *http.ServeMux, token, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestPluginSdui_NoAuth_401(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, _ := newPluginSduiTestMux(t, stub, nil)

	assert.Equal(t, http.StatusUnauthorized, sduiCall(mux, "", http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section", "").Code)
	assert.Equal(t, http.StatusUnauthorized, sduiCall(mux, "", http.MethodPost, "/api/v1/plugins/plg-1/sdui/home.section/actions", `{"name":"a"}`).Code)
	assert.Empty(t, stub.renders)
}

// The document goes out as the client contract writes it, with the viewer
// and the slot's context read from the token and the query.
func TestPluginSdui_Render_200(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Sanitize(map[string]any{
		"refresh": float64(60),
		"nodes":   []any{map[string]any{"type": "text", "value": "Hello"}},
	})}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	w := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar?mediaId=m-1&libraryId=lib_2&surface=tv&version=1", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":60,"nodes":[{"type":"text","value":"Hello","tone":"default"}]}`, w.Body.String())
	require.Len(t, stub.renders, 1)
	assert.Equal(t, appplugin.SduiRequest{
		PluginID: "plg-1", Slot: "media.detail.sidebar", Surface: "tv", Locale: "fr",
		MediaID: "m-1", LibraryID: "lib_2", UserID: "user-1", ProfileID: "profile-1",
	}, stub.renders[0])
}

func TestPluginSdui_SurfaceDefaultsToOther(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	w := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":0,"nodes":[]}`, w.Body.String())
	assert.Equal(t, "other", stub.renders[0].Surface)
}

// A client that renders another schema version is told which one this server
// speaks, and the plugin is not asked.
func TestPluginSdui_UnsupportedVersion_400(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	w := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section?version=2", "")

	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.JSONEq(t, `{"message":"unsupported schema version","supported":[1]}`, w.Body.String())
	assert.Empty(t, stub.renders)
}

func TestPluginSdui_InvalidQuery_400(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	for _, target := range []string{
		"/api/v1/plugins/plg-1/sdui/home.section?surface=fridge",
		"/api/v1/plugins/plg-1/sdui/home.section?mediaId=..%2F..%2Fetc",
		"/api/v1/plugins/plg-1/sdui/home.section?mediaId=a%20b",
		"/api/v1/plugins/plg-1/sdui/home.section?libraryId=" + strings.Repeat("a", 65),
		"/api/v1/plugins/plg-1/sdui/Home_Section",
	} {
		assert.Equal(t, http.StatusBadRequest, sduiCall(mux, token, http.MethodGet, target, "").Code, target)
	}
	assert.Empty(t, stub.renders)
}

func TestPluginSdui_ErrorsMapToStatuses(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
	}{
		"not found":  {appplugin.ErrSduiNotFound, http.StatusNotFound},
		"bad answer": {appplugin.ErrSduiBadAnswer, http.StatusBadGateway},
		"no answer":  {appplugin.ErrSduiNoAnswer, http.StatusGatewayTimeout},
		"other":      {assert.AnError, http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			mux, token := newPluginSduiTestMux(t, &stubSduiRenderer{err: tc.err}, nil)
			w := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section", "")
			assert.Equal(t, tc.code, w.Code)
			var body map[string]string
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.NotEmpty(t, body["message"])
		})
	}
}

func TestPluginSdui_Action_200(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Sanitize(map[string]any{"nodes": []any{map[string]any{"type": "text", "value": "Saved"}}})}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	w := sduiCall(mux, token, http.MethodPost, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar/actions?mediaId=m-1&surface=mobile",
		`{"name":"note.save","params":{"stars":"4"}}`)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":0,"nodes":[{"type":"text","value":"Saved","tone":"default"}]}`, w.Body.String())
	require.Len(t, stub.invokes, 1)
	assert.Equal(t, appplugin.SduiAction{Name: "note.save", Params: map[string]string{"stars": "4"}}, stub.invokes[0])
	assert.Equal(t, "m-1", stub.renders[0].MediaID)
	assert.Equal(t, "mobile", stub.renders[0].Surface)
}

// Only an action a sanitized document can carry is handed to the plugin.
func TestPluginSdui_Action_InvalidBody_400(t *testing.T) {
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, token := newPluginSduiTestMux(t, stub, nil)

	tooMany := map[string]string{}
	for i := range sdui.MaxParams + 1 {
		tooMany["k"+strings.Repeat("a", i)] = "v"
	}
	tooManyJSON, err := json.Marshal(map[string]any{"name": "a", "params": tooMany})
	require.NoError(t, err)

	for name, body := range map[string]string{
		"not json":         `{`,
		"no name":          `{}`,
		"bad name":         `{"name":"has space"}`,
		"bad param name":   `{"name":"a","params":{"__proto__":"x"}}`,
		"param not string": `{"name":"a","params":{"n":1}}`,
		"param too long":   `{"name":"a","params":{"k":"` + strings.Repeat("é", sdui.MaxString+1) + `"}}`,
		"too many params":  string(tooManyJSON),
		"body too large":   `{"name":"a","params":{"k":"` + strings.Repeat("a", pluginSduiMaxActionBody) + `"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := sduiCall(mux, token, http.MethodPost, "/api/v1/plugins/plg-1/sdui/home.section/actions", body)
			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
	}
	assert.Empty(t, stub.invokes)
}

func TestPluginSdui_RateLimited_429(t *testing.T) {
	limiter := ratelimit.NewWithBurst(2, 0.001)
	t.Cleanup(limiter.Stop)
	stub := &stubSduiRenderer{doc: sdui.Empty()}
	mux, token := newPluginSduiTestMux(t, stub, limiter)

	codes := []int{}
	for range 3 {
		codes = append(codes, sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section", "").Code)
	}
	assert.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}, codes)
	assert.Len(t, stub.renders, 2)
}

// The routes over the real service: what a plugin answers reaches the client
// sanitized, and a plugin that does not declare the slot is a 404.
func TestPluginSdui_OverTheService(t *testing.T) {
	repo := pluginfakes.NewFakePluginRepository()
	require.NoError(t, repo.Create(t.Context(), &domainplugin.Plugin{
		ID: "plg-1", Name: "native", Enabled: true, Status: domainplugin.Running,
		Sdui: []domainplugin.SduiSurface{{Slot: "home.section"}},
	}))
	runner := pluginfakes.NewFakePluginRunner()
	runner.AskFunc = func(context.Context, string, string, map[string]any, time.Duration) (domainplugin.Answer, error) {
		return domainplugin.Answer{Handled: true, JSON: map[string]any{"nodes": []any{
			map[string]any{"type": "link", "label": "Out", "to": "https://example.org"},
			map[string]any{"type": "script", "src": "x.js"},
		}}}, nil
	}
	mux, token := newPluginSduiTestMux(t, appplugin.NewSduiService(repo, runner, nil), nil)

	w := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.section", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":0,"nodes":[{"type":"link","label":"Out","to":"","tone":"default"}]}`, w.Body.String())

	assert.Equal(t, http.StatusNotFound, sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/home.hero", "").Code)
	assert.Equal(t, http.StatusNotFound, sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-9/sdui/home.section", "").Code)
}

// The viewer list names each plugin's native surfaces, as an array even when
// it has none, so a client can tell which slots to ask for.
func TestPluginPublicList_SduiSurfaces(t *testing.T) {
	repo := pluginfakes.NewFakePluginRepository()
	native := runningPlugin()
	native.ID, native.Name = "native-1", "Native"
	native.Sdui = []domainplugin.SduiSurface{{Slot: "home.section"}}
	require.NoError(t, repo.Create(t.Context(), native))
	require.NoError(t, repo.Create(t.Context(), runningPlugin()))

	mux, _, userToken := newPluginPublicTestMux(t, repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plugins", nil)
	req.Header.Set("Authorization", "Bearer "+userToken)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Plugins []struct {
			ID   string            `json:"id"`
			Sdui []json.RawMessage `json:"sdui"`
		} `json:"plugins"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	got := map[string]string{}
	for _, p := range resp.Plugins {
		require.NotNil(t, p.Sdui, p.ID)
		raw, err := json.Marshal(p.Sdui)
		require.NoError(t, err)
		got[p.ID] = string(raw)
	}
	assert.Equal(t, map[string]string{"native-1": `[{"slot":"home.section"}]`, "weather-1": `[]`}, got)
}
