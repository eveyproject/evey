package plugin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
)

func sduiPlugin(id string, perms ...string) *plugindomain.Plugin {
	return &plugindomain.Plugin{
		ID: id, Name: id, Enabled: true, Status: plugindomain.Running, Permissions: perms,
		Sdui: []plugindomain.SduiSurface{{Slot: "media.detail.sidebar"}},
	}
}

type sduiAsk struct {
	event   string
	payload map[string]any
	timeout time.Duration
}

// sduiFixture is a service over one plugin whose answer the test sets.
func sduiFixture(t *testing.T, p *plugindomain.Plugin, answer plugindomain.Answer, askErr error) (*appplugin.SduiService, *[]sduiAsk) {
	t.Helper()
	repo := plgfakes.NewFakePluginRepository()
	require.NoError(t, repo.Create(context.Background(), p))
	runner := plgfakes.NewFakePluginRunner()
	asks := &[]sduiAsk{}
	runner.AskFunc = func(_ context.Context, _ string, eventType string, payload map[string]any, timeout time.Duration) (plugindomain.Answer, error) {
		*asks = append(*asks, sduiAsk{eventType, payload, timeout})
		return answer, askErr
	}
	return appplugin.NewSduiService(repo, runner, nil), asks
}

var sduiReq = appplugin.SduiRequest{
	PluginID: "notes", Slot: "media.detail.sidebar", Surface: "tv", Locale: "fr",
	MediaID: "m1", UserID: "u1", ProfileID: "p1",
}

// The plugin is asked "sdui.render" with the documented payload, and its
// answer comes back sanitized.
func TestSduiService_Render_AsksThePluginAndSanitizes(t *testing.T) {
	answer := plugindomain.Answer{Handled: true, JSON: map[string]any{
		"version": float64(1),
		"refresh": float64(2),
		"nodes": []any{
			map[string]any{"type": "text", "value": "Seen twice", "tone": "neon"},
			map[string]any{"type": "link", "label": "Admin", "to": "/admin"},
			map[string]any{"type": "iframe", "src": "https://example.org"},
		},
	}}
	svc, asks := sduiFixture(t, sduiPlugin("notes"), answer, nil)

	doc, err := svc.Render(context.Background(), sduiReq)
	require.NoError(t, err)

	require.Len(t, *asks, 1)
	ask := (*asks)[0]
	assert.Equal(t, appplugin.SduiRenderEvent, ask.event)
	assert.Positive(t, ask.timeout)
	assert.Equal(t, map[string]any{
		"slot":           "media.detail.sidebar",
		"schema_version": 1,
		"surface":        "tv",
		"locale":         "fr",
		"context":        map[string]any{"media_id": "m1"},
	}, ask.payload)

	assert.Equal(t, 1, doc.Version)
	assert.Equal(t, "stack", doc.Layout)
	assert.Equal(t, 10, doc.Refresh)
	require.Len(t, doc.Nodes, 2)
	assert.Equal(t, "default", doc.Nodes[0]["tone"])
	assert.Empty(t, doc.Nodes[1]["to"])
}

// Who is watching reaches the plugin only when it holds api.user.
func TestSduiService_UserReachesOnlyAPluginWithAPIUser(t *testing.T) {
	answer := plugindomain.Answer{Handled: true, JSON: map[string]any{"nodes": []any{}}}

	svc, asks := sduiFixture(t, sduiPlugin("notes", "api.library"), answer, nil)
	_, err := svc.Render(context.Background(), sduiReq)
	require.NoError(t, err)
	assert.NotContains(t, (*asks)[0].payload, "user")

	svc, asks = sduiFixture(t, sduiPlugin("notes", "api.user"), answer, nil)
	_, err = svc.Render(context.Background(), sduiReq)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"id": "u1", "profile_id": "p1"}, (*asks)[0].payload["user"])
}

// A plugin holding prefs gets a grant on the viewer's prefs: good while it
// answers, void once it has, and never handed to a plugin without prefs.
func TestSduiService_ViewerGrantLastsWhileThePluginAnswers(t *testing.T) {
	grants := plugindomain.NewViewerGrants(time.Now)
	repo := plgfakes.NewFakePluginRepository()
	require.NoError(t, repo.Create(context.Background(), sduiPlugin("notes", "prefs")))
	require.NoError(t, repo.Create(context.Background(), &plugindomain.Plugin{
		ID: "plain", Name: "plain", Enabled: true, Status: plugindomain.Running,
		Sdui: []plugindomain.SduiSurface{{Slot: "media.detail.sidebar"}},
	}))
	runner := plgfakes.NewFakePluginRunner()
	var granted string
	var during [2]string
	var duringErr error
	runner.AskFunc = func(_ context.Context, pluginID, _ string, payload map[string]any, _ time.Duration) (plugindomain.Answer, error) {
		granted, _ = payload["viewer"].(string)
		if granted != "" {
			during[0], during[1], duringErr = grants.Resolve(pluginID, granted)
		}
		return plugindomain.Answer{Handled: true, JSON: map[string]any{"nodes": []any{}}}, nil
	}
	svc := appplugin.NewSduiService(repo, runner, nil).WithViewerGrants(grants)

	_, err := svc.Render(context.Background(), sduiReq)
	require.NoError(t, err)
	require.NotEmpty(t, granted)
	require.NoError(t, duringErr)
	assert.Equal(t, [2]string{"u1", "p1"}, during)
	_, _, err = grants.Resolve("notes", granted)
	require.ErrorIs(t, err, plugindomain.ErrViewerGrantInvalid, "void once the plugin has answered")

	req := sduiReq
	req.PluginID = "plain"
	granted = ""
	_, err = svc.Render(context.Background(), req)
	require.NoError(t, err)
	assert.Empty(t, granted, "no grant without the prefs permission")
}

func TestSduiService_Invoke_SendsTheAction(t *testing.T) {
	answer := plugindomain.Answer{Handled: true, JSON: map[string]any{"nodes": []any{map[string]any{"type": "text", "value": "Saved"}}}}
	svc, asks := sduiFixture(t, sduiPlugin("notes"), answer, nil)

	doc, err := svc.Invoke(context.Background(), sduiReq, appplugin.SduiAction{Name: "note.save", Params: map[string]string{"stars": "4"}})
	require.NoError(t, err)

	ask := (*asks)[0]
	assert.Equal(t, appplugin.SduiActionEvent, ask.event)
	assert.Equal(t, map[string]any{"name": "note.save", "params": map[string]any{"stars": "4"}}, ask.payload["action"])
	require.Len(t, doc.Nodes, 1)
	assert.Equal(t, "Saved", doc.Nodes[0]["value"])
}

// A plugin that is absent, disabled, stopped, or that does not declare the
// slot is one and the same "not found", and is never asked.
func TestSduiService_NotFound(t *testing.T) {
	disabled := sduiPlugin("notes")
	disabled.Enabled = false
	stopped := sduiPlugin("notes")
	stopped.Status = plugindomain.Stopped
	noSurface := sduiPlugin("notes")
	noSurface.Sdui = nil
	otherSlot := sduiPlugin("notes")
	otherSlot.Sdui = []plugindomain.SduiSurface{{Slot: "home.section"}}

	for name, p := range map[string]*plugindomain.Plugin{
		"absent": sduiPlugin("someone-else"), "disabled": disabled, "stopped": stopped,
		"no surface": noSurface, "other slot": otherSlot,
	} {
		t.Run(name, func(t *testing.T) {
			svc, asks := sduiFixture(t, p, plugindomain.Answer{Handled: true}, nil)
			_, err := svc.Render(context.Background(), sduiReq)
			require.ErrorIs(t, err, appplugin.ErrSduiNotFound)
			assert.Empty(t, *asks)
		})
	}
}

func TestSduiService_NoAnswer(t *testing.T) {
	svc, _ := sduiFixture(t, sduiPlugin("notes"), plugindomain.Answer{}, errors.New("deadline exceeded"))
	_, err := svc.Render(context.Background(), sduiReq)
	require.ErrorIs(t, err, appplugin.ErrSduiNoAnswer)
}

// A plugin that declines, or answers without a document, has nothing to
// show: an empty document, not an error.
func TestSduiService_DeclinedIsAnEmptyDocument(t *testing.T) {
	for name, answer := range map[string]plugindomain.Answer{
		"declined":    {Handled: false, JSON: map[string]any{"nodes": []any{map[string]any{"type": "text", "value": "ignored"}}}},
		"no document": {Handled: true},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := sduiFixture(t, sduiPlugin("notes"), answer, nil)
			doc, err := svc.Render(context.Background(), sduiReq)
			require.NoError(t, err)
			assert.Equal(t, 1, doc.Version)
			assert.NotNil(t, doc.Nodes)
			assert.Empty(t, doc.Nodes)
		})
	}
}

// A document of another schema version is the plugin's mistake (it was told
// the version in the request): an error, not a silently empty surface.
func TestSduiService_UnsupportedVersionIsABadAnswer(t *testing.T) {
	answer := plugindomain.Answer{Handled: true, JSON: map[string]any{"version": float64(2), "nodes": []any{}}}
	svc, _ := sduiFixture(t, sduiPlugin("notes"), answer, nil)
	_, err := svc.Render(context.Background(), sduiReq)
	require.ErrorIs(t, err, appplugin.ErrSduiBadAnswer)
}
