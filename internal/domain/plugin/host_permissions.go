package plugin

// HostPermissions are the permissions the host page enforces itself, for a
// bridge call it answers on the viewer's own session (media.trash,
// media.request and media.merge: the host shows its own confirmation, then
// calls an admin endpoint). The public plugin list names the ones each plugin holds, and
// nothing else of its permissions.
var HostPermissions = map[string]bool{
	"media.trash":   true,
	"media.request": true,
	"media.merge":   true,
	// media.gaps is a token scope as well (the plugin reads the gaps with
	// its own token). It is listed here too because the host answers one
	// bridge call of its own for it, the poster of a saga's film, and must
	// know which plugin may ask. Listing it changes nothing a token may do.
	"media.gaps": true,
}

// GrantedHostPermissions returns the host permissions among perms, in order.
func GrantedHostPermissions(perms []string) []string {
	out := []string{}
	for _, p := range perms {
		if HostPermissions[p] {
			out = append(out, p)
		}
	}
	return out
}
