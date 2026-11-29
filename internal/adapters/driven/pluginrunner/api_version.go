package pluginrunner

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

// StructAPIRefusal is the status a plugin on the retired API is parked
// with, worded for the administrator.
type StructAPIRefusal struct{ Version string }

func (e *StructAPIRefusal) Error() string {
	v := e.Version
	if v == "" {
		v = "1"
	}
	return "This plugin uses plugin API version " + v + ", which Evey " + plugin.StructAPIRetiredIn +
		" and later no longer accept: update the plugin."
}

// negotiateAPIVersion asks the plugin its API version, records it, and
// refuses a plugin not on the current version once the Struct API is retired.
func (r *Runner) negotiateAPIVersion(ctx context.Context, client *ipcClient, pluginID string) error {
	version, err := client.GetCapabilities(ctx)
	if err != nil {
		// Initialize, next, tells a dead plugin apart; until then it is on
		// the oldest version.
		slog.WarnContext(ctx, "plugin GetCapabilities failed, read as API version 1",
			slog.String("pluginID", pluginID), slog.Any("err", err))
		version = ""
	}
	client.setAPIVersion(version)
	r.apiUsage.Declare(pluginID, version)
	if version != plugin.APIVersionCurrent && r.structAPIIsRetired() {
		return &StructAPIRefusal{Version: version}
	}
	return nil
}

// versionAtLeast compares two X.Y.Z versions ("v" prefix allowed). A version
// that is not one (a "dev" build) is never at least anything; a pre-release
// is below its release.
func versionAtLeast(v, target string) bool {
	a, pre, ok := parseVersion(v)
	if !ok {
		return false
	}
	b, _, ok := parseVersion(target)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return !pre
}

func parseVersion(v string) (parts [3]int, prerelease, ok bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		prerelease = v[i] == '-'
		v = v[:i]
	}
	fields := strings.Split(v, ".")
	if len(fields) != 3 {
		return parts, false, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parts, false, false
		}
		parts[i] = n
	}
	return parts, prerelease, true
}
