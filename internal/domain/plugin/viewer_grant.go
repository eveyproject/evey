package plugin

// viewer_grant.go - a plugin backend's short-lived right to the prefs of the
// viewer it is drawing for.
//
// The prefs a web module keeps for the viewer live in the plugin data store
// under (plugin, user, profile). A plugin's backend reaches the plugin's own
// row only (no user, no profile). When the server asks a plugin holding the
// "prefs" permission for a native surface, it hands it a grant: an opaque
// string bound to that plugin and to the viewer, good while the plugin
// answers. The backend names it in GetData, SetData, DeleteData and
// ListDataKeys to reach that viewer's prefs - the very values the plugin's
// web module reads - and no one else's.

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

// PermissionPrefs lets a plugin keep values per viewer: its web module
// through the bridge, its backend through a viewer grant.
const PermissionPrefs = "prefs"

// ErrViewerGrantInvalid: the grant is unknown, expired, revoked, or was
// issued to another plugin. One error for all four, so a plugin learns
// nothing from trying.
var ErrViewerGrantInvalid = errors.New("viewer grant unknown, expired or not this plugin's")

// ViewerGrants holds the grants handed out and not yet expired.
type ViewerGrants struct {
	mu      sync.Mutex
	now     func() time.Time
	byToken map[string]viewerGrant
}

type viewerGrant struct {
	pluginID  string
	userID    string
	profileID string
	expires   time.Time
}

// NewViewerGrants builds an empty store; now is the clock (time.Now).
func NewViewerGrants(now func() time.Time) *ViewerGrants {
	return &ViewerGrants{now: now, byToken: map[string]viewerGrant{}}
}

// Issue hands pluginID a grant on the prefs of userID's profileID (empty:
// the user's own scope, as for a web module without an active profile). It
// lapses after ttl, or when revoke is called, whichever comes first.
func (g *ViewerGrants) Issue(pluginID, userID, profileID string, ttl time.Duration) (token string, revoke func(), err error) {
	if pluginID == "" || userID == "" {
		return "", func() {}, errors.New("viewer grant needs a plugin and a user")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", func() {}, err
	}
	token = base64.RawURLEncoding.EncodeToString(raw[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for t, v := range g.byToken {
		if !now.Before(v.expires) {
			delete(g.byToken, t)
		}
	}
	g.byToken[token] = viewerGrant{pluginID: pluginID, userID: userID, profileID: profileID, expires: now.Add(ttl)}
	return token, func() {
		g.mu.Lock()
		delete(g.byToken, token)
		g.mu.Unlock()
	}, nil
}

// Resolve returns the viewer a grant names, if pluginID holds it and it
// has not lapsed.
func (g *ViewerGrants) Resolve(pluginID, token string) (userID, profileID string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.byToken[token]
	if !ok || token == "" || v.pluginID != pluginID || !g.now().Before(v.expires) {
		return "", "", ErrViewerGrantInvalid
	}
	return v.userID, v.profileID, nil
}
