package plugin

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrServerTooOld refuses a plugin whose min_evey_version is above the
// running server's.
var ErrServerTooOld = errors.New("plugin requires a newer server")

// CheckMinEveyVersion refuses a plugin that needs a newer Evey than server.
// An unknown server version (unset, or a dev build that is not semver) and
// a manifest naming no version check nothing.
//
// It is the first thing read from a manifest, before its permissions,
// capabilities or keys: a plugin written for a later Evey may name what
// this one does not know, and the administrator must read "needs Evey X",
// not a parse error about a name.
func CheckMinEveyVersion(name, minVersion, server string) error {
	srv := strings.TrimPrefix(strings.TrimSpace(server), "v")
	minV := strings.TrimPrefix(strings.TrimSpace(minVersion), "v")
	if minV == "" || srv == "" || srv[0] < '0' || srv[0] > '9' {
		return nil
	}
	if CompareSemver(minV, srv) > 0 {
		if name == "" {
			name = "this plugin"
		}
		return fmt.Errorf("%w: %s needs Evey %s or later, this server is %s", ErrServerTooOld, name, minV, srv)
	}
	return nil
}

// CompareSemver compares two semver strings (X.Y.Z). Returns -1, 0, or 1.
// Pre-release labels are ignored for numeric comparison.
func CompareSemver(a, b string) int {
	pa, pb := semverParts(a), semverParts(b)
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func semverParts(v string) [3]int {
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.SplitN(v, ".", 3)
	var out [3]int
	for i := range 3 {
		if i < len(parts) {
			out[i], _ = strconv.Atoi(parts[i])
		}
	}
	return out
}
