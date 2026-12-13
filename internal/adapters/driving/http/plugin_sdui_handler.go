package httpapi

// plugin_sdui_handler.go - the server-driven UI surfaces of the plugins.
//
// A client that draws a slot asks here for the document of each plugin that
// declares an SDUI surface in it (the "sdui" list of GET /api/v1/plugins),
// and renders that document with its own components. The plugin's answer is
// normalized by sdui.Sanitize before it leaves: a client never receives a
// node type, a tone or a navigation target outside the schema.
//
//	GET  /api/v1/plugins/{id}/sdui/{slot}          the slot's document
//	POST /api/v1/plugins/{id}/sdui/{slot}/actions  a pressed "invoke" button; answers the new document
//
// Both take the slot's context in the query: mediaId, libraryId, surface
// (web, mobile, tv, other) and version, the schema version the client
// renders.
//
// The context is the caller's claim, so it is checked before a plugin sees
// it: a media item or a library the viewer cannot open is answered like a
// surface that does not exist.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/sdui"
	"github.com/eveyproject/evey/internal/domain/shared"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// pluginSduiMaxActionBody bounds the body of an action: a name and at most
// sdui.MaxParams short parameters.
const pluginSduiMaxActionBody = 16 << 10

var (
	pluginSduiSlotRe = regexp.MustCompile(`^[a-z0-9.]{1,64}$`)
	// pluginSduiContextIDRe bounds a media or library id before it is handed
	// to a plugin: ids are opaque here, never a path or a query.
	pluginSduiContextIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// PluginSduiRenderer is the slice of appplugin.SduiService the routes drive.
type PluginSduiRenderer interface {
	Render(ctx context.Context, req appplugin.SduiRequest) (sdui.Document, error)
	Invoke(ctx context.Context, req appplugin.SduiRequest, action appplugin.SduiAction) (sdui.Document, error)
}

// pluginSduiAccess decides whether the viewer may hand a plugin the context
// they name. A plugin reads the host with its own permissions, not the
// viewer's: given the id of an item the viewer cannot open, it could draw
// that item's title or state for them. The same three checks as the media
// routes: the item exists, its library is one of the viewer's, and the
// active profile's parental settings let it through.
type pluginSduiAccess struct {
	media     MediaItemGetter
	libraries LibraryAccessChecker
	parental  ParentalChecker
}

// allows reports whether req's media item and library are the viewer's to
// see. A request with no context has nothing to check. It fails closed: a
// context it has no means to check is refused, and so is a failed lookup.
func (a pluginSduiAccess) allows(ctx context.Context, claims *domainuser.Claims, req appplugin.SduiRequest) bool {
	if req.MediaID == "" && req.LibraryID == "" {
		return true
	}
	if claims == nil {
		return false
	}
	if req.MediaID != "" {
		if a.media == nil {
			return false
		}
		item, err := a.media.GetMediaItem(ctx, req.MediaID)
		if err != nil || item == nil {
			return false
		}
		if !a.libraryAllowed(ctx, claims, item.LibraryID) {
			return false
		}
		if !claims.IsAdmin && a.parental != nil && a.parental.BlockedByParental(ctx, claims.ProfileID, item) {
			return false
		}
	}
	return req.LibraryID == "" || a.libraryAllowed(ctx, claims, shared.LibraryID(req.LibraryID))
}

func (a pluginSduiAccess) libraryAllowed(ctx context.Context, claims *domainuser.Claims, id shared.LibraryID) bool {
	if claims.IsAdmin {
		return true
	}
	if a.libraries == nil {
		return false
	}
	ok, err := a.libraries.HasAccess(ctx, shared.UserID(claims.UserID), id)
	if err != nil {
		slog.WarnContext(ctx, "plugin sdui: library access check failed", slog.String("user_id", claims.UserID), slog.String("library_id", string(id)), slog.Any("err", err))
		return false
	}
	return ok
}

type pluginSduiActionBody struct {
	Name   string            `json:"name"`
	Params map[string]string `json:"params"`
}

// valid reports whether the action is one a sanitized document can carry:
// the same bounds as sdui.Sanitize puts on an "invoke" action.
func (b *pluginSduiActionBody) valid() bool {
	if !sdui.ValidName(b.Name) || len(b.Params) > sdui.MaxParams {
		return false
	}
	for k, v := range b.Params {
		if !sdui.ValidName(k) || utf8.RuneCountInString(v) > sdui.MaxString {
			return false
		}
	}
	return true
}

// registerPluginSduiRoutes mounts the two SDUI routes, for any signed-in
// user, behind the same limiter. access is required, not optional: without
// its checkers every request that names a media item or a library is
// refused.
func registerPluginSduiRoutes(mux *http.ServeMux, tokenGen domainuser.TokenGenerator, renderer PluginSduiRenderer, limiter *ratelimit.Limiter, access pluginSduiAccess) {
	authMw := httpAuthMiddleware(tokenGen)

	mux.HandleFunc("GET /api/v1/plugins/{id}/sdui/{slot}", authMw(ratelimit.MiddlewareFunc(limiter, func(w http.ResponseWriter, r *http.Request) {
		req, ok := pluginSduiRequest(w, r, access)
		if !ok {
			return
		}
		doc, err := renderer.Render(r.Context(), req)
		writePluginSdui(w, r, req, doc, err)
	})))

	mux.HandleFunc("POST /api/v1/plugins/{id}/sdui/{slot}/actions", authMw(ratelimit.MiddlewareFunc(limiter, func(w http.ResponseWriter, r *http.Request) {
		req, ok := pluginSduiRequest(w, r, access)
		if !ok {
			return
		}
		var body pluginSduiActionBody
		r.Body = http.MaxBytesReader(w, r.Body, pluginSduiMaxActionBody)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.valid() {
			http.Error(w, `{"message":"invalid action"}`, http.StatusBadRequest)
			return
		}
		doc, err := renderer.Invoke(r.Context(), req, appplugin.SduiAction{Name: body.Name, Params: body.Params})
		writePluginSdui(w, r, req, doc, err)
	})))
}

// pluginSduiRequest reads the path and the query into a request; on a value
// outside its bounds it answers 400 and returns false, and on a context the
// viewer cannot see, the 404 of a surface that does not exist: the two must
// not be told apart, or the route says which ids exist.
func pluginSduiRequest(w http.ResponseWriter, r *http.Request, access pluginSduiAccess) (appplugin.SduiRequest, bool) {
	q := r.URL.Query()
	req := appplugin.SduiRequest{
		PluginID:  r.PathValue("id"),
		Slot:      r.PathValue("slot"),
		Surface:   q.Get("surface"),
		MediaID:   q.Get("mediaId"),
		LibraryID: q.Get("libraryId"),
	}
	claims := HTTPClaimsFromContext(r.Context())
	if claims != nil {
		req.UserID, req.ProfileID, req.Locale = claims.UserID, claims.ProfileID, claims.Locale
	}
	if req.Surface == "" {
		req.Surface = "other"
	}
	// The one schema version this server speaks; a client that renders
	// another is told which, instead of being sent a document it would drop.
	if v := q.Get("version"); v != "" && v != strconv.Itoa(sdui.Version) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "unsupported schema version", "supported": []int{sdui.Version}})
		return req, false
	}
	bad := !pluginSduiSlotRe.MatchString(req.Slot) ||
		!slices.Contains(appplugin.SduiSurfaces, req.Surface) ||
		(req.MediaID != "" && !pluginSduiContextIDRe.MatchString(req.MediaID)) ||
		(req.LibraryID != "" && !pluginSduiContextIDRe.MatchString(req.LibraryID))
	if bad {
		http.Error(w, `{"message":"invalid sdui request"}`, http.StatusBadRequest)
		return req, false
	}
	// An administration slot is drawn for an administrator only, and its
	// actions (they write the plugin's server config) are taken from one
	// only. Anyone else is told the surface does not exist.
	if domainplugin.IsAdminSlot(req.Slot) && (claims == nil || !claims.IsAdmin) {
		writePluginSdui(w, r, req, sdui.Document{}, appplugin.ErrSduiNotFound)
		return req, false
	}
	if !access.allows(r.Context(), claims, req) {
		writePluginSdui(w, r, req, sdui.Document{}, appplugin.ErrSduiNotFound)
		return req, false
	}
	return req, true
}

// writePluginSdui answers with the document, or with the status of what kept
// the plugin from giving one.
func writePluginSdui(w http.ResponseWriter, r *http.Request, req appplugin.SduiRequest, doc sdui.Document, err error) {
	ctx := r.Context()
	w.Header().Set("Content-Type", "application/json")
	// A document is the viewer's own (it may name what they watch) and only
	// as fresh as its "refresh": no shared or stored copy.
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case err == nil:
		if encErr := json.NewEncoder(w).Encode(doc); encErr != nil {
			slog.WarnContext(ctx, "encode sdui document", slog.Any("err", encErr))
		}
	case errors.Is(err, appplugin.ErrSduiNotFound):
		http.Error(w, `{"message":"sdui surface not found"}`, http.StatusNotFound)
	case errors.Is(err, appplugin.ErrSduiBadAnswer):
		slog.WarnContext(ctx, "plugin sdui: unsupported document", slog.String("plugin_id", req.PluginID), slog.String("slot", req.Slot))
		http.Error(w, `{"message":"the plugin answered with an unsupported document"}`, http.StatusBadGateway)
	case errors.Is(err, appplugin.ErrSduiNoAnswer):
		logInternal(ctx, "plugin sdui: no answer", err, slog.String("plugin_id", req.PluginID), slog.String("slot", req.Slot))
		http.Error(w, `{"message":"the plugin did not answer"}`, http.StatusGatewayTimeout)
	default:
		logInternal(ctx, "plugin sdui", err, slog.String("plugin_id", req.PluginID), slog.String("slot", req.Slot))
		http.Error(w, `{"message":"internal error"}`, http.StatusInternalServerError)
	}
}
