package plugin

import (
	"strings"
	"testing"
)

func TestNormalizeLanRoutes(t *testing.T) {
	got, err := NormalizeLanRoutes([]string{"post /api/v3/movie/", " GET   /api/v3/rootfolder", "POST /api/v3/movie"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "POST /api/v3/movie" || got[1] != "GET /api/v3/rootfolder" {
		t.Fatalf("got %q", got)
	}
	for _, bad := range []string{"", "POST", "DELETE /a", "PUT /a", "GET a", "GET /a?x", "GET /a#x", "GET /a/../b", "GET /a/./b", "GET /a//b", "GET /a%2fb", "GET /a%2E%2E", "GET /a%5cb"} {
		if _, err := NormalizeLanRoutes([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	many := make([]string, maxLanRoutes+1)
	for i := range many {
		many[i] = "GET /a"
	}
	if _, err := NormalizeLanRoutes(many); err == nil {
		t.Error("too many routes accepted")
	}
}

func TestLanRouteAllowed(t *testing.T) {
	routes := []string{"POST /api/v3/movie", "GET /api/v3/rootfolder", "GET /"}
	allowed := []struct{ m, p string }{
		{"POST", "/api/v3/movie"}, {"POST", "/api/v3/movie/"}, {"POST", "/api/v3/movie/import?x=1"},
		{"GET", "/anything/at/all"}, {"HEAD", "/api/v3/rootfolder"}, {"get", "/api/v3/rootfolder"},
	}
	for _, c := range allowed {
		if !LanRouteAllowed(routes, c.m, c.p) {
			t.Errorf("%s %s refused", c.m, c.p)
		}
	}
	refused := []struct{ m, p string }{
		{"POST", "/api/v3/movies"}, {"POST", "/api/v3/moviefile"}, {"POST", "/api/v3/moviefile/1"}, {"POST", "/api/v3"}, {"POST", "/api/v3/movie/../command"},
		{"POST", "/api/v3/movie/%2e%2e/command"}, {"POST", "/api/v3/movie%2f..%2fcommand"}, {"POST", "/api/v3/movie?_method=DELETE"},
		{"POST", "/api/v3/movie//x"}, {"DELETE", "/api/v3/movie"}, {"POST", ""}, {"POST", "/api/v3/movie/%zz"},
		{"POST", "/api/v3/movie/..;/command"}, {"POST", "/api/v3/movie/.;x/a"}, {"POST", "/api/v3/movie/;/a"},
		{"POST", "/api/v3/movie/%c0%ae%c0%ae/command"}, {"POST", "/api/v3/movie/%C1%9C"},
	}
	for _, c := range refused {
		if LanRouteAllowed(routes, c.m, c.p) {
			t.Errorf("%s %s allowed", c.m, c.p)
		}
	}
	if LanRouteAllowed(nil, "GET", "/") {
		t.Error("no routes allowed a call")
	}
}

func TestNormalizeLanBasePath(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "/radarr": "/radarr", "/radarr/": "/radarr", "/apps/radarr": "/apps/radarr", "/a%20b": "/a%20b"} {
		if got, err := NormalizeLanBasePath(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"radarr", "//radarr", "/radarr/..", "/a/../b", "/a/..;/b", "/a/.;x", "/%2e%2e", "/a%2fb", "/a%5Cb", "/a%2E",
		"/%c0%ae", "/%C1%9C", "/a//b", "/a?x", "/a#x", "/a b", "/a\\b", "/a@b", "/a%zz", "/" + strings.Repeat("a", maxLanBasePath),
	} {
		if _, err := NormalizeLanBasePath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
