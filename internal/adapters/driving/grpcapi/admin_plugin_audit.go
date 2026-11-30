package grpcapi

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	"github.com/eveyproject/evey/internal/domain/plugin"
)

// auditPlugin records a plugin administration act against the calling admin.
func (d *adminPluginHandler) auditPlugin(ctx context.Context, action, pluginID string, details map[string]any) {
	recordPluginAudit(ctx, d.activitySvc, action, pluginID, details)
}

func recordPluginAudit(ctx context.Context, svc *appactivity.CommandService, action, pluginID string, details map[string]any) {
	userID := ""
	if c := interceptors.ClaimsFromContext(ctx); c != nil {
		userID = c.UserID
	}
	var rid *string
	if pluginID != "" {
		rid = &pluginID
	}
	recordAudit(ctx, svc, userID, action, "plugin", rid, details)
}

// pluginAuditDetails is what an install or update entry says of the plugin.
func pluginAuditDetails(p *plugin.Plugin, source string) map[string]any {
	details := map[string]any{}
	if p != nil {
		details["name"] = p.Name
		details["version"] = p.Version
		details["permissions"] = append([]string{}, p.Permissions...)
	}
	if s := auditSource(source); s != "" {
		details["source"] = s
	}
	return details
}

// auditSource keeps a source's scheme, host and path: a query or userinfo
// may carry a token.
func auditSource(source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return ""
	}
	u, err := url.Parse(source)
	if err != nil || u.Host == "" {
		if i := strings.IndexAny(source, "?#"); i >= 0 {
			source = source[:i]
		}
		return source
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}

// changedConfigKeys lists the keys whose value differs between two configs,
// sorted; never the values.
func changedConfigKeys(before, after map[string]any) []string {
	keys := map[string]bool{}
	for k, v := range after {
		old, ok := before[k]
		if !ok || stringFromInterface(old) != stringFromInterface(v) {
			keys[k] = true
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			keys[k] = true
		}
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// NewLanAutoRevokeAuditor records a LAN grant dropped by an update. The
// auto-updater has no admin, so the entry carries the caller's user when
// there is one and none otherwise; reason says which update.
func NewLanAutoRevokeAuditor(svc *appactivity.CommandService) appplugin.LanAutoRevokeHook {
	return func(ctx context.Context, revoked *plugin.LanDestination, reason string) {
		if revoked == nil {
			return
		}
		details := appplugin.LanAuditDetails(revoked)
		details["reason"] = reason
		recordPluginAudit(ctx, svc, "plugin_lan_revoke", revoked.PluginID, details)
	}
}
