package plugin

// sdui_surface.go - asking a plugin for the server-driven UI of a slot.
//
// A plugin that declares a slot under "sdui" in its manifest is sent the
// event "sdui.render" (in payload_json) each time a client draws that slot,
// and "sdui.action" when the viewer presses a button whose action is
// "invoke". It answers in OnEvent's response, like every other request the
// server makes of a plugin: no new RPC.
//
// Request payload:
//
//	{"slot": "media.detail.sidebar", "schema_version": 1,
//	 "surface": "web"|"mobile"|"tv"|"other", "locale": "fr",
//	 "context": {"media_id": "...", "library_id": "..."}  (the keys the slot has),
//	 "user": {"id": "...", "profile_id": "..."}           (only with the api.user permission),
//	 "viewer": "..."                                      (only with the prefs permission),
//	 "action": {"name": "...", "params": {"k": "v"}}}     (sdui.action only)
//
// Answer (handled true): result_json is the document,
//
//	{"version": 1, "layout": "stack", "refresh": 60, "nodes": [...]}
//
// which sdui.Sanitize normalizes before any client sees it. handled false, or
// an answer without a document, is a surface with nothing to show.
//
// "viewer" is a grant on the viewer's prefs (plugin.ViewerGrants): named in
// GetData, SetData, DeleteData or ListDataKeys, it reaches the values the
// plugin's web module keeps for this viewer. It says nothing of who the
// viewer is, and lapses once the plugin has answered.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/sdui"
)

const (
	// SduiRenderEvent asks a plugin for the document of one of its slots.
	SduiRenderEvent = "sdui.render"
	// SduiActionEvent tells a plugin the viewer pressed an "invoke" button;
	// the answer is the slot's new document.
	SduiActionEvent = "sdui.action"

	// PermissionAPIUser lets a plugin know which user and profile a surface
	// is drawn for.
	PermissionAPIUser = "api.user"

	// sduiAskTimeout bounds one answer. A slot is drawn while a screen
	// opens: a plugin that needs longer answers from what it already holds
	// and lets "refresh" bring the rest.
	sduiAskTimeout = 5 * time.Second
)

var (
	// ErrSduiNotFound: no enabled, running plugin of that id declares an
	// SDUI surface in that slot. One error for all three, so a caller cannot
	// tell a disabled plugin from an absent one.
	ErrSduiNotFound = errors.New("no such sdui surface")
	// ErrSduiNoAnswer: the plugin did not answer in time, or not at all.
	ErrSduiNoAnswer = errors.New("the plugin did not answer")
	// ErrSduiBadAnswer: the plugin answered with a document of a schema
	// version this server does not speak.
	ErrSduiBadAnswer = errors.New("the plugin answered with an unsupported document")
)

// SduiSurfaces lists the values of SduiRequest.Surface.
var SduiSurfaces = []string{"web", "mobile", "tv", "other"}

// SduiRequest is one client asking for the document of a slot.
type SduiRequest struct {
	PluginID string
	Slot     string
	// Surface is the kind of client drawing the slot, one of SduiSurfaces.
	Surface string
	Locale  string
	// MediaID and LibraryID are the slot's context; empty when the slot has
	// none.
	MediaID   string
	LibraryID string
	// UserID and ProfileID identify the viewer. They reach the plugin only
	// when it holds the api.user permission.
	UserID    string
	ProfileID string
}

// SduiAction is the "invoke" action of a pressed button.
type SduiAction struct {
	Name   string
	Params map[string]string
}

// SduiService renders the SDUI surfaces of the installed plugins.
type SduiService struct {
	plugins plugin.PluginRepository
	runner  plugin.PluginRunner
	waker   pluginWaker
	timeout time.Duration
	assets  SduiAssets
	grants  *plugin.ViewerGrants
}

// SduiAssets measures the file behind a picture of a document: kind is
// sdui.AssetImage or sdui.AssetVideo, path is relative to the plugin's
// web_root. It answers false for a file that is missing, over its kind's
// size limit, or not of the format the schema allows.
type SduiAssets interface {
	Check(pluginID, webRoot, kind, path string) bool
}

// WithAssets makes the service check the files a document's pictures name
// before it sends the document. Without it every well-formed path passes.
func (s *SduiService) WithAssets(assets SduiAssets) *SduiService {
	s.assets = assets
	return s
}

// WithViewerGrants makes the service hand a plugin holding the prefs
// permission a grant on the viewer's prefs with each request. Without it no
// grant is given.
func (s *SduiService) WithViewerGrants(grants *plugin.ViewerGrants) *SduiService {
	s.grants = grants
	return s
}

// NewSduiService builds the service; waker may be nil (no low-memory
// profile).
func NewSduiService(plugins plugin.PluginRepository, runner plugin.PluginRunner, waker pluginWaker) *SduiService {
	return &SduiService{plugins: plugins, runner: runner, waker: waker, timeout: sduiAskTimeout}
}

// Render asks the plugin for the document of req.Slot.
func (s *SduiService) Render(ctx context.Context, req SduiRequest) (sdui.Document, error) {
	return s.ask(ctx, SduiRenderEvent, req, nil)
}

// Invoke hands the plugin a pressed button's action and returns the slot's
// new document.
func (s *SduiService) Invoke(ctx context.Context, req SduiRequest, action SduiAction) (sdui.Document, error) {
	return s.ask(ctx, SduiActionEvent, req, &action)
}

func (s *SduiService) ask(ctx context.Context, event string, req SduiRequest, action *SduiAction) (sdui.Document, error) {
	p, err := s.plugins.GetByID(ctx, req.PluginID)
	if err != nil || p == nil || !p.Enabled || p.Status != plugin.Running || !p.HasSduiSlot(req.Slot) {
		return sdui.Document{}, ErrSduiNotFound
	}
	if s.waker != nil {
		s.waker.EnsureStarted(ctx, p.ID)
		s.waker.Touch(p.ID)
	}
	payload := sduiPayload(p, req, action)
	if s.grants != nil && req.UserID != "" && slices.Contains(p.Permissions, plugin.PermissionPrefs) {
		// Good while the plugin answers: revoked as soon as it has, and
		// bounded by the answer's own deadline should anything hold it.
		token, revoke, grantErr := s.grants.Issue(p.ID, req.UserID, req.ProfileID, s.timeout+time.Second)
		if grantErr != nil {
			return sdui.Document{}, fmt.Errorf("viewer grant: %w", grantErr)
		}
		defer revoke()
		payload["viewer"] = token
	}
	answer, err := s.runner.Ask(ctx, p.ID, event, payload, s.timeout)
	if err != nil {
		return sdui.Document{}, fmt.Errorf("%w: %w", ErrSduiNoAnswer, err)
	}
	if !answer.Handled || answer.JSON == nil {
		return sdui.Empty(), nil
	}
	if !sdui.SupportedVersion(answer.JSON) {
		return sdui.Document{}, ErrSduiBadAnswer
	}
	if s.assets == nil {
		return sdui.Sanitize(answer.JSON), nil
	}
	return sdui.SanitizeWith(answer.JSON, func(kind, path string) bool {
		// A plugin without a web_root serves no file at all.
		return p.WebRoot != "" && s.assets.Check(p.ID, p.WebRoot, kind, path)
	}), nil
}

// sduiPayload is the request as the plugin reads it.
func sduiPayload(p *plugin.Plugin, req SduiRequest, action *SduiAction) map[string]any {
	slotContext := map[string]any{}
	if req.MediaID != "" {
		slotContext["media_id"] = req.MediaID
	}
	if req.LibraryID != "" {
		slotContext["library_id"] = req.LibraryID
	}
	payload := map[string]any{
		"slot":           req.Slot,
		"schema_version": sdui.Version,
		"surface":        req.Surface,
		"locale":         req.Locale,
		"context":        slotContext,
	}
	if slices.Contains(p.Permissions, PermissionAPIUser) {
		payload["user"] = map[string]any{"id": req.UserID, "profile_id": req.ProfileID}
	}
	if action != nil {
		params := make(map[string]any, len(action.Params))
		for k, v := range action.Params {
			params[k] = v
		}
		payload["action"] = map[string]any{"name": action.Name, "params": params}
	}
	return payload
}
