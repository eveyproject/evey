package pluginrunner

var KnownCapabilities = map[string]bool{
	"metadata.provider":   true,
	"media.read":          true,
	"media.write":         true,
	"webhook.receiver":    true,
	"notification.sender": true,
	// request.fulfiller: the plugin hands approved media requests to a tool
	// ("request.fulfill") once the administrator designated it, and reports
	// their progress (UpdateRequestStatus).
	"request.fulfiller": true,
}

var KnownPermissions = map[string]bool{
	"network":             true,
	"filesystem":          true,
	"media.read":          true,
	"media.write":         true,
	"api.library":         true,
	"api.user":            true,
	"api.metadata":        true,
	"notification.sender": true,
	"subprocess":          true,
	// native-binary lets a plugin bundle compiled blobs / archives that
	// the static analyzer can't inspect. Opt-in only: the installer
	// blocks the install unless this permission is declared in the
	// manifest so the admin sees and accepts the elevated risk.
	"native-binary": true,
	// hardware.gpu grants the plugin the host's DRM render node
	// (/dev/dri/renderD12N) so it can run GPU compute (AI/ML, VAAPI). It is
	// the HIGHEST-risk permission: a render fd is a direct line into the
	// kernel GPU driver (ioctl attack surface) and a *per-GPU* - not
	// per-tenant - memory boundary shared with Evey's own transcoder. Admin-
	// only, deny-by-default, first-party/trusted plugins only. The grant is
	// the render node ALONE (never card0/dxg/nvidia*/kfd). See
	// docs/plugins.md + [[gpu-plugin-security]] for the residual risk the
	// install consent must surface.
	"hardware.gpu": true,
	// public: the iframe may read the non-sensitive media projection
	// (title/poster/year - never file paths). prefs: the iframe may read/write
	// the current user's preferences in this plugin's namespace. Both are
	// enforced deny-by-default on the scoped plugin token (see
	// internal/pkg/auth.AllowedPluginScopes + rbac PluginMethodScopes).
	"public": true,
	"prefs":  true,
	// media.files adds each media item's file path and size to what `public`
	// returns, and only on an administrator's session (the token issuer
	// drops the scope for anyone else).
	"media.files": true,
	// media.gaps: what the libraries miss, worked out by the server from the
	// catalog it stored. Administrators only (dropped from anyone else's token).
	"media.gaps": true,
	// media.trash lets the interface of an admin.nav page ask the host to move
	// media files to the library trash. The host, not the plugin, shows the
	// confirmation and calls the admin endpoint on the administrator's own
	// session; it is never a token scope (see plugin.HostPermissions).
	"media.trash": true,
	// media.request lets the interface of an admin.nav page ask the host to
	// request films the libraries miss. Host-only like media.trash: the host
	// shows the confirmation, from the server's own resolution of each film,
	// and creates the approved requests on the administrator's own session.
	"media.request": true,
	// media.merge lets the interface of an admin.nav page ask the host to
	// merge two entries of one series. Host-only like media.trash: the host
	// shows the confirmation, from the server's own plan of the moves, and
	// calls the admin endpoint on the administrator's own session.
	"media.merge": true,
	// network.lan: the plugin may reach ONE server of the administrator's own
	// network, and only once the administrator has typed and confirmed it
	// (FetchLan). The manifest names no host: the destination is the
	// administrator's to choose.
	"network.lan": true,
	// history.import: the plugin may hand the host watch records read from
	// another media server (ImportWatchHistory), written to the profiles the
	// administrator mapped, during an import the administrator started.
	"history.import": true,
}
