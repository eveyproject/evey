package plugin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// LanRoute is one entry of a manifest's lan_routes: a method and a path
// prefix the plugin may call on its LAN destination, "POST /api/v3/movie".
// The key the host adds gives every right on the tool, so FetchLan refuses
// whatever no route names.
type LanRoute struct {
	Method string
	Prefix string
}

// String is the route as the manifest writes it and the administrator reads it.
func (r LanRoute) String() string { return r.Method + " " + r.Prefix }

// LanRouteMethods are the methods a route may name.
var LanRouteMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost}

const (
	maxLanRoutes      = 64
	maxLanRoutePrefix = 256
)

// ParseLanRoute reads "METHOD /prefix". The prefix is a path with no query,
// no dot segment, no empty segment and no percent-encoded separator or dot:
// it is compared with the request's path as it travels.
func ParseLanRoute(s string) (LanRoute, error) {
	method, prefix, ok := strings.Cut(strings.TrimSpace(s), " ")
	if !ok {
		return LanRoute{}, fmt.Errorf("lan_routes entry %q: want \"METHOD /path\"", s)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	prefix = strings.TrimSpace(prefix)
	if !slices.Contains(LanRouteMethods, method) {
		return LanRoute{}, fmt.Errorf("lan_routes entry %q: method must be one of %s", s, strings.Join(LanRouteMethods, ", "))
	}
	if len(prefix) > maxLanRoutePrefix || !strings.HasPrefix(prefix, "/") || strings.ContainsAny(prefix, "?#") {
		return LanRoute{}, fmt.Errorf("lan_routes entry %q: the path must start with / and carry no query", s)
	}
	if prefix != "/" {
		prefix = strings.TrimSuffix(prefix, "/")
	}
	if err := checkLanRoutePath(prefix); err != nil {
		return LanRoute{}, fmt.Errorf("lan_routes entry %q: %w", s, err)
	}
	return LanRoute{Method: method, Prefix: prefix}, nil
}

// NormalizeLanRoutes parses every entry and returns them in their canonical
// spelling, without duplicates, in the manifest's order.
func NormalizeLanRoutes(entries []string) ([]string, error) {
	if len(entries) > maxLanRoutes {
		return nil, fmt.Errorf("lan_routes: at most %d entries", maxLanRoutes)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		r, err := ParseLanRoute(e)
		if err != nil {
			return nil, err
		}
		if s := r.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// maxLanBasePath bounds the base path of a LAN destination.
const maxLanBasePath = 256

// ErrLanInvalidBasePath refuses a base path the server could read as
// another one, or that carries what a path does not.
var ErrLanInvalidBasePath = errors.New("invalid base path")

// NormalizeLanBasePath reads the path a LAN destination answers under, as
// the administrator typed it after the port: "" or "/" is the root (""), a
// trailing "/" is dropped. It must start with "/" and pass the checks a
// plugin's path passes (no "." or ".." segment, "..;" included, no empty
// segment, no percent-encoded "/", "\" or ".", no "%c0"/"%c1"), with no
// query, fragment, whitespace, control character or backslash.
func NormalizeLanBasePath(p string) (string, error) {
	if p == "" || p == "/" {
		return "", nil
	}
	if len(p) > maxLanBasePath || p[0] != '/' || strings.HasPrefix(p, "//") {
		return "", ErrLanInvalidBasePath
	}
	for _, r := range p {
		if r <= 0x20 || r == 0x7f || r == '\\' || r == '?' || r == '#' || r == '@' {
			return "", ErrLanInvalidBasePath
		}
	}
	if checkLanRoutePath(p) != nil {
		return "", ErrLanInvalidBasePath
	}
	if _, err := url.PathUnescape(p); err != nil {
		return "", ErrLanInvalidBasePath
	}
	return strings.TrimSuffix(p, "/"), nil
}

// errLanPathAmbiguous: a path a server could read as another one.
var errLanPathAmbiguous = errors.New("the path carries a dot segment, an empty segment or an encoded separator")

// checkLanRoutePath refuses what a server could resolve to a path other than
// the one compared: "." and ".." segments, also followed by a ";" parameter
// (Java servers read "..;" as ".."), "//", percent-encoded "/", "\" and "."
// (a server may decode them before routing), and the overlong UTF-8 lead
// bytes "%c0" and "%c1" (old decoders read "%c0%ae" as ".").
func checkLanRoutePath(p string) error {
	lower := strings.ToLower(p)
	for _, enc := range []string{"%2f", "%5c", "%2e", "%c0", "%c1"} {
		if strings.Contains(lower, enc) {
			return errLanPathAmbiguous
		}
	}
	// One trailing slash is an ordinary spelling of the same path.
	rest := strings.TrimSuffix(p[1:], "/")
	if rest == "" {
		return nil
	}
	for seg := range strings.SplitSeq(rest, "/") {
		if i := strings.IndexByte(seg, ';'); i >= 0 {
			seg = seg[:i]
		}
		if seg == "" || seg == "." || seg == ".." {
			return errLanPathAmbiguous
		}
	}
	return nil
}

// LanRouteAllowed reports whether a FetchLan call (method, and the path the
// plugin gave, query included) falls under one of the declared routes. A
// route covers its prefix and what lies below it, segment by segment:
// "/api/v3/movie" covers "/api/v3/movie" and "/api/v3/movie/12", never
// "/api/v3/movies". A GET route also covers HEAD. A path a server could read
// as another one is refused whatever the routes.
func LanRouteAllowed(routes []string, method, path string) bool {
	p := path
	if i := strings.IndexByte(p, '?'); i >= 0 {
		// Some frameworks read "_method" as the real method of a POST.
		q, err := url.ParseQuery(p[i+1:])
		if err != nil {
			return false
		}
		for k := range q {
			if strings.EqualFold(k, "_method") {
				return false
			}
		}
		p = p[:i]
	}
	if p == "" || checkLanRoutePath(p) != nil {
		return false
	}
	if _, err := url.PathUnescape(p); err != nil {
		return false
	}
	method = strings.ToUpper(method)
	for _, raw := range routes {
		r, err := ParseLanRoute(raw)
		if err != nil {
			continue
		}
		if r.Method != method && (r.Method != http.MethodGet || method != http.MethodHead) {
			continue
		}
		if r.Prefix == "/" || p == r.Prefix || strings.HasPrefix(p, r.Prefix+"/") {
			return true
		}
	}
	return false
}
