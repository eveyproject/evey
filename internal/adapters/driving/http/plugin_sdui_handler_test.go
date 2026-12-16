package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/sdui"
	"github.com/eveyproject/evey/internal/domain/shared"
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

// sduiTestAccess is the viewer's world in these tests: user-1 holds a grant
// to lib_2 alone, m-1 lives there, m-other in a library they hold no grant
// to, and m-adult in lib_2 but past the profile's parental settings.
type sduiTestAccess struct {
	failLibraries bool
}

func (sduiTestAccess) GetMediaItem(_ context.Context, id string) (*domainlibrary.MediaItem, error) {
	lib, ok := map[string]shared.LibraryID{"m-1": "lib_2", "m-adult": "lib_2", "m-other": "lib_9"}[id]
	if !ok {
		return nil, errors.New("no such media item")
	}
	return &domainlibrary.MediaItem{ID: shared.MediaItemID(id), LibraryID: lib}, nil
}

func (a sduiTestAccess) HasAccess(_ context.Context, userID shared.UserID, libraryID shared.LibraryID) (bool, error) {
	if a.failLibraries {
		return false, errors.New("database unavailable")
	}
	return userID == "user-1" && libraryID == "lib_2", nil
}

func (sduiTestAccess) BlockedByParental(_ context.Context, _ string, item *domainlibrary.MediaItem) bool {
	return item.ID == "m-adult"
}

func newSduiTestAccess() pluginSduiAccess {
	a := sduiTestAccess{}
	return pluginSduiAccess{media: a, libraries: a, parental: a}
}

func newPluginSduiTestMux(t *testing.T, renderer PluginSduiRenderer, limiter *ratelimit.Limiter) (*http.ServeMux, string) {
	t.Helper()
	return newPluginSduiTestMuxFor(t, renderer, limiter, newSduiTestAccess(), domainuser.Claims{UserID: "user-1", ProfileID: "profile-1", Locale: "fr"})
}

func newPluginSduiTestMuxFor(t *testing.T, renderer PluginSduiRenderer, limiter *ratelimit.Limiter, access pluginSduiAccess, claims domainuser.Claims) (*http.ServeMux, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	gen := auth.NewJWTGenerator(key, time.Minute)
	token, err := gen.GenerateAccessToken(claims)
	require.NoError(t, err)
	if limiter == nil {
		limiter = ratelimit.NewWithBurst(1000, 1000)
		t.Cleanup(limiter.Stop)
	}
	mux := http.NewServeMux()
	registerPluginSduiRoutes(mux, gen, renderer, limiter, access)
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
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":60,"nodes":[{"type":"text","value":"Hello","tone":"default","size":"md","weight":"regular"}]}`, w.Body.String())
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
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":0,"nodes":[{"type":"text","value":"Saved","tone":"default","size":"md","weight":"regular"}]}`, w.Body.String())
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

// A slot declared both as a web module and as a native surface is listed
// once, under the kind the plugin's UI mode chooses, and the other one under
// "held": a client that knows nothing of modes draws one of the two, and one
// that cannot draw the chosen kind still finds the other.
func TestPluginPublicList_DualSlotListedOnceByUIMode(t *testing.T) {
	type listed struct {
		Frontend []json.RawMessage `json:"frontend"`
		Sdui     []json.RawMessage `json:"sdui"`
		Held     struct {
			Frontend []json.RawMessage `json:"frontend"`
			Sdui     []json.RawMessage `json:"sdui"`
		} `json:"held"`
	}
	const frame, surface = `[{"slot":"home.section","src":"dist/index.js"}]`, `[{"slot":"home.section"}]`
	cases := []struct {
		name             string
		preferred, admin domainplugin.UIMode
		frontend, sdui   string
		heldFrontend     string
		heldSdui         string
	}{
		{"nobody chose: native", "", "", `[]`, surface, frame, `[]`},
		{"the author prefers the web module", domainplugin.UIModeWebview, "", frame, `[]`, `[]`, surface},
		{"the admin overrides the author", domainplugin.UIModeWebview, domainplugin.UIModeNative, `[]`, surface, frame, `[]`},
		{"the admin chooses the web module", "", domainplugin.UIModeWebview, frame, `[]`, `[]`, surface},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := pluginfakes.NewFakePluginRepository()
			dual := runningPlugin()
			dual.Frontend = []domainplugin.FrontModule{{Slot: "home.section", Src: "dist/index.js"}}
			dual.Sdui = []domainplugin.SduiSurface{{Slot: "home.section"}}
			dual.PreferredUI, dual.UIMode = tc.preferred, tc.admin
			require.NoError(t, repo.Create(t.Context(), dual))

			mux, _, userToken := newPluginPublicTestMux(t, repo)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/plugins", nil)
			req.Header.Set("Authorization", "Bearer "+userToken)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)

			var resp struct {
				Plugins []listed `json:"plugins"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
			require.Len(t, resp.Plugins, 1)
			raw := func(v []json.RawMessage) string {
				require.NotNil(t, v, "a list is never null")
				b, err := json.Marshal(v)
				require.NoError(t, err)
				return string(b)
			}
			got := resp.Plugins[0]
			assert.Equal(t, tc.frontend, raw(got.Frontend), "frontend")
			assert.Equal(t, tc.sdui, raw(got.Sdui), "sdui")
			assert.Equal(t, tc.heldFrontend, raw(got.Held.Frontend), "held.frontend")
			assert.Equal(t, tc.heldSdui, raw(got.Held.Sdui), "held.sdui")
		})
	}
}

// A plugin reads the host with its own permissions, so the context a viewer
// names is checked before the plugin sees it: what they cannot open is
// answered exactly like a surface that does not exist, on both routes, and
// the plugin is never asked.
func TestPluginSdui_ContextTheViewerCannotSee_404(t *testing.T) {
	const notFound = `{"message":"sdui surface not found"}`
	viewer := domainuser.Claims{UserID: "user-1", ProfileID: "profile-1"}
	cases := []struct {
		name   string
		query  string
		access pluginSduiAccess
		claims domainuser.Claims
	}{
		{"media item of a library without a grant", "mediaId=m-other", newSduiTestAccess(), viewer},
		{"media item that does not exist", "mediaId=m-404", newSduiTestAccess(), viewer},
		{"media item past the profile's parental settings", "mediaId=m-adult", newSduiTestAccess(), viewer},
		{"library without a grant", "libraryId=lib_9", newSduiTestAccess(), viewer},
		{"visible media item named with a library without a grant", "mediaId=m-1&libraryId=lib_9", newSduiTestAccess(), viewer},
		{"another user's grant", "libraryId=lib_2", newSduiTestAccess(), domainuser.Claims{UserID: "user-2", ProfileID: "profile-2"}},
		{"failed library lookup", "libraryId=lib_2", pluginSduiAccess{media: sduiTestAccess{}, libraries: sduiTestAccess{failLibraries: true}}, viewer},
		{"media item with no checker wired", "mediaId=m-1", pluginSduiAccess{}, viewer},
		{"library with no checker wired", "libraryId=lib_2", pluginSduiAccess{}, viewer},
		{"media item that does not exist, for an admin", "mediaId=m-404", newSduiTestAccess(), domainuser.Claims{UserID: "admin-1", IsAdmin: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubSduiRenderer{}
			mux, token := newPluginSduiTestMuxFor(t, stub, nil, tc.access, tc.claims)

			get := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar?"+tc.query, "")
			post := sduiCall(mux, token, http.MethodPost, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar/actions?"+tc.query, `{"name":"rate"}`)

			for _, w := range []*httptest.ResponseRecorder{get, post} {
				assert.Equal(t, http.StatusNotFound, w.Code)
				assert.JSONEq(t, notFound, w.Body.String())
				assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			}
			assert.Empty(t, stub.renders, "the plugin must not be handed the context")
		})
	}
}

// The symmetric case: the same check lets through what the viewer can open,
// an admin's reach over every library and past the parental settings, and a
// request that names no context whatever is wired.
func TestPluginSdui_ContextTheViewerCanSee_200(t *testing.T) {
	viewer := domainuser.Claims{UserID: "user-1", ProfileID: "profile-1"}
	admin := domainuser.Claims{UserID: "admin-1", ProfileID: "profile-9", IsAdmin: true}
	cases := []struct {
		name   string
		query  string
		access pluginSduiAccess
		claims domainuser.Claims
	}{
		{"media item of a granted library", "mediaId=m-1", newSduiTestAccess(), viewer},
		{"granted library", "libraryId=lib_2", newSduiTestAccess(), viewer},
		{"both", "mediaId=m-1&libraryId=lib_2", newSduiTestAccess(), viewer},
		{"admin, library without a grant", "mediaId=m-other&libraryId=lib_9", newSduiTestAccess(), admin},
		{"admin, past the parental settings", "mediaId=m-adult", newSduiTestAccess(), admin},
		{"no context, no checker wired", "", pluginSduiAccess{}, viewer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubSduiRenderer{}
			mux, token := newPluginSduiTestMuxFor(t, stub, nil, tc.access, tc.claims)

			get := sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar?"+tc.query, "")
			post := sduiCall(mux, token, http.MethodPost, "/api/v1/plugins/plg-1/sdui/media.detail.sidebar/actions?"+tc.query, `{"name":"rate"}`)

			assert.Equal(t, http.StatusOK, get.Code)
			assert.Equal(t, http.StatusOK, post.Code)
			assert.Len(t, stub.renders, 2)
		})
	}
}

// An administration slot is drawn for, and its actions taken from, an
// administrator only: they write the plugin's server config. Anyone else is
// told the surface does not exist, and the plugin is never asked.
func TestPluginSdui_AdminSlot(t *testing.T) {
	const target = "/api/v1/plugins/plg-1/sdui/admin.plugin.config"
	call := func(claims domainuser.Claims) (get, post *httptest.ResponseRecorder, asked int) {
		stub := &stubSduiRenderer{}
		mux, token := newPluginSduiTestMuxFor(t, stub, nil, newSduiTestAccess(), claims)
		get = sduiCall(mux, token, http.MethodGet, target, "")
		post = sduiCall(mux, token, http.MethodPost, target+"/actions", `{"name":"units","params":{"value":"celsius"}}`)
		return get, post, len(stub.renders)
	}

	get, post, asked := call(domainuser.Claims{UserID: "user-1", ProfileID: "profile-1"})
	for _, w := range []*httptest.ResponseRecorder{get, post} {
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.JSONEq(t, `{"message":"sdui surface not found"}`, w.Body.String())
	}
	assert.Zero(t, asked, "the plugin must not hear from someone who is not an administrator")

	get, post, asked = call(domainuser.Claims{UserID: "admin-1", ProfileID: "profile-9", IsAdmin: true})
	assert.Equal(t, http.StatusOK, get.Code)
	assert.Equal(t, http.StatusOK, post.Code)
	assert.Equal(t, 2, asked)

	// A slot of the viewer's own settings stays open to everyone signed in.
	stub := &stubSduiRenderer{}
	mux, token := newPluginSduiTestMuxFor(t, stub, nil, newSduiTestAccess(), domainuser.Claims{UserID: "user-1", ProfileID: "profile-1"})
	assert.Equal(t, http.StatusOK, sduiCall(mux, token, http.MethodGet, "/api/v1/plugins/plg-1/sdui/settings.user.appearance", "").Code)
}
