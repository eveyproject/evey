package httpapi

import (
	"context"
	"log/slog"
	"net"
	"net/http"

	appactivity "github.com/eveyproject/evey/internal/app/activity"
	"github.com/eveyproject/evey/internal/domain/activity"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// installedPlugins lists the plugins already installed, so the upload route
// can tell an update (same id, kept across versions) from a first install.
type installedPlugins interface {
	List(ctx context.Context) ([]*domainplugin.Plugin, error)
}

// installedIDs is the set of installed plugin ids; nil when it cannot be read,
// in which case the upload is recorded as an install.
func installedIDs(ctx context.Context, src installedPlugins) map[string]bool {
	if src == nil {
		return nil
	}
	list, err := src.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "list plugins before upload", slog.Any("err", err))
		return nil
	}
	ids := make(map[string]bool, len(list))
	for _, p := range list {
		ids[p.ID] = true
	}
	return ids
}

// auditPluginUpload records an install or an update through the upload route
// against the calling admin: the archive's plugin, its version and its
// permissions.
func auditPluginUpload(r *http.Request, svc *appactivity.CommandService, p *domainplugin.Plugin, wasInstalled bool) {
	if svc == nil || p == nil {
		return
	}
	id := p.ID
	action := "install_plugin"
	if wasInstalled {
		action = "update_plugin"
	}
	e := &activity.AuditLogEntry{
		Action:       action,
		ResourceType: "plugin",
		ResourceID:   &id,
		Details: map[string]any{
			"name":        p.Name,
			"version":     p.Version,
			"permissions": append([]string{}, p.Permissions...),
			"source":      "upload",
		},
	}
	if claims := HTTPClaimsFromContext(r.Context()); claims != nil {
		e.UserID = shared.UserID(claims.UserID)
		e.ProfileID = shared.ProfileID(claims.ProfileID)
	}
	ip, ua := r.RemoteAddr, r.UserAgent()
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	e.ClientIP, e.UserAgent = &ip, &ua
	if err := svc.CreateAuditEntry(r.Context(), e); err != nil {
		slog.WarnContext(r.Context(), "audit log failed", slog.String("action", e.Action), slog.Any("err", err))
	}
}
