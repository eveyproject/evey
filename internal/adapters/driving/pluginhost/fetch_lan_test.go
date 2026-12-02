package pluginhost

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const lanSecret = "s3cr3t-key-value"

type fakeLanResolver struct {
	d   *plugindomain.LanDestination
	err error
	// asked is every source id FetchLan asked for.
	asked []string
}

func (f *fakeLanResolver) ResolveForFetch(_ context.Context, _, sourceID string) (*plugindomain.LanDestination, error) {
	f.asked = append(f.asked, sourceID)
	if f.err != nil {
		return nil, f.err
	}
	if f.d == nil || (sourceID != "" && sourceID != f.d.SourceID) {
		return nil, plugindomain.ErrLanNotGranted
	}
	d := *f.d
	return &d, nil
}

// recorded is what the test server received.
type recorded struct {
	mu      sync.Mutex
	headers http.Header
	query   url.Values
	paths   []string
	methods []string
	body    []byte
}

func (r *recorded) record(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.headers = req.Header.Clone()
	r.query = req.URL.Query()
	r.paths = append(r.paths, req.URL.Path)
	r.methods = append(r.methods, req.Method)
	r.body, _ = io.ReadAll(req.Body)
}

// lanTestClient stands in for the LAN dialer, which refuses loopback: it
// dials the test server only on the granted port, and keeps the production
// TLS configuration so the pin is checked as in production.
func useLanTestClient(t *testing.T, srvAddr string) *[]ssrf.LanOptions {
	t.Helper()
	var seen []ssrf.LanOptions
	prev := newLanClient
	newLanClient = func(o ssrf.LanOptions) *http.Client {
		seen = append(seen, o)
		return &http.Client{
			Timeout: o.Timeout,
			Transport: &http.Transport{
				Proxy: nil,
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					if _, p, _ := net.SplitHostPort(addr); p != strconv.Itoa(o.Port) {
						return nil, ssrf.ErrLanRefused
					}
					var d net.Dialer
					return d.DialContext(ctx, network, srvAddr)
				},
				TLSClientConfig:   ssrf.LanTLSConfig(o.CertSHA256),
				DisableKeepAlives: true,
			},
		}
	}
	t.Cleanup(func() { newLanClient = prev })
	return &seen
}

type lanSetup struct {
	h    *HostServer
	rec  *recorded
	srv  *httptest.Server
	dest *plugindomain.LanDestination
	lan  *fakeLanResolver
	opts *[]ssrf.LanOptions
	plg  *plugindomain.Plugin
}

func newLanSetup(t *testing.T, handler http.HandlerFunc, tlsServer bool) *lanSetup {
	t.Helper()
	s := &lanSetup{rec: &recorded{}}
	wrapped := func(w http.ResponseWriter, r *http.Request) {
		s.rec.record(r)
		if handler != nil {
			handler(w, r)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}
	if tlsServer {
		s.srv = httptest.NewTLSServer(http.HandlerFunc(wrapped))
	} else {
		s.srv = httptest.NewServer(http.HandlerFunc(wrapped))
	}
	t.Cleanup(s.srv.Close)
	u, _ := url.Parse(s.srv.URL)
	port, _ := strconv.Atoi(u.Port())
	s.dest = &plugindomain.LanDestination{
		PluginID: "plg-lan", SourceID: "src-living", Scheme: u.Scheme, Host: "media.lan", Port: port, PinnedIP: "192.168.1.20",
		InjectMode: plugindomain.LanInjectHeader, InjectName: "X-Api-Key", Secret: lanSecret,
	}
	if tlsServer {
		s.dest.CertSHA256 = ssrf.SPKISHA256(s.srv.Certificate())
	}
	s.lan = &fakeLanResolver{d: s.dest}
	s.plg = &plugindomain.Plugin{ID: "plg-lan", Enabled: true, Permissions: []string{plugindomain.PermissionNetworkLAN}, LanRoutes: []string{"GET /", "POST /"}}
	s.h = NewHostServer(noopMediaQuerier{}, &fakePluginStore{plugin: s.plg}, nil, nil, nil).
		WithLanDestinations(s.lan).WithRealIPHeader("X-Client-IP")
	s.opts = useLanTestClient(t, u.Host)
	return s
}

func (s *lanSetup) fetch(path string, headers map[string]string) (*pluginv1.FetchResponse, error) {
	return s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: path, Headers: headers})
}

func TestFetchLan_HappyPathDialsThePinnedAddress(t *testing.T) {
	s := newLanSetup(t, nil, false)
	resp, err := s.fetch("/System/Info?x=1", nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if resp.StatusCode != 200 || string(resp.Body) != "ok" {
		t.Fatalf("resp %d %q", resp.StatusCode, resp.Body)
	}
	o := (*s.opts)[0]
	if !o.IP.Equal(net.ParseIP("192.168.1.20")) || o.Port != s.dest.Port {
		t.Fatalf("client options %+v", o)
	}
	if s.rec.paths[0] != "/System/Info" || s.rec.query.Get("x") != "1" {
		t.Fatalf("server saw %v %v", s.rec.paths, s.rec.query)
	}
}

func TestFetchLan_PathForms(t *testing.T) {
	s := newLanSetup(t, nil, false)
	bad := []string{
		"", "Users", "//evil.example/x", "/\\evil", "/a\\b", "/a\r\nX: y", "/a b", "/a\tb", "/a#frag", "/a\x00",
		"http://evil.example/x", "https://media.lan/x", "@evil.example/x", "/" + strings.Repeat("a", maxLanPathBytes),
	}
	for _, p := range bad {
		if _, err := s.fetch(p, nil); status.Code(err) != codes.InvalidArgument {
			t.Errorf("path %q: want InvalidArgument, got %v", p, err)
		}
	}
	if len(s.rec.paths) != 0 {
		t.Fatalf("a refused path reached the server: %v", s.rec.paths)
	}
	// A path that looks like userinfo stays a path on the granted host.
	if _, err := s.fetch("/@evil.example/x", nil); err != nil {
		t.Fatalf("path with @: %v", err)
	}
	if s.rec.paths[0] != "/@evil.example/x" {
		t.Fatalf("server saw %v", s.rec.paths)
	}
}

func TestFetchLan_MethodAndHeaderLimits(t *testing.T) {
	s := newLanSetup(t, nil, false)
	for _, m := range []string{"PUT", "DELETE", "PATCH", "OPTIONS"} {
		if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: "/", Method: m}); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: "/", Body: []byte("x")}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("GET with a body: %v", err)
	}
	big := make([]byte, maxLanBodyBytes+1)
	if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: "/", Method: "POST", Body: big}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("POST over the cap: %v", err)
	}
	if _, err := s.fetch("/", map[string]string{"X-Big": strings.Repeat("a", maxFetchHeaderBytes+1)}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("big headers: %v", err)
	}
	if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: "/", Method: "head"}); err != nil {
		t.Fatalf("HEAD: %v", err)
	}
}

func TestFetchLan_RedirectReturnedNotFollowed(t *testing.T) {
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			_, _ = io.WriteString(w, "followed")
			return
		}
		http.Redirect(w, r, "/next", http.StatusFound)
	}, false)
	resp, err := s.fetch("/start", nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if resp.StatusCode != http.StatusFound || resp.Headers["Location"] != "/next" {
		t.Fatalf("resp %d %v", resp.StatusCode, resp.Headers)
	}
	if len(s.rec.paths) != 1 {
		t.Fatalf("redirect followed: %v", s.rec.paths)
	}
}

var forwardingProbe = map[string]string{
	"X-Forwarded-For":     "10.0.0.1",
	"X-Forwarded-Host":    "evil",
	"X-Forwarded-Proto":   "https",
	"Forwarded":           "for=10.0.0.1",
	"X-Real-IP":           "10.0.0.1",
	"Via":                 "1.1 proxy",
	"x-client-ip":         "10.0.0.1",
	"True-Client-IP":      "10.0.0.1",
	"CF-Connecting-IP":    "10.0.0.1",
	"Fastly-Client-IP":    "10.0.0.1",
	"X-Cluster-Client-IP": "10.0.0.1",
	"Host":                "spoofed",
	"X-Test":              "kept",
}

func assertForwardingDropped(t *testing.T, got http.Header) {
	t.Helper()
	for k := range forwardingProbe {
		if k == "X-Test" || k == "Host" {
			continue
		}
		if v := got.Get(k); v != "" {
			t.Errorf("header %s reached the server: %q", k, v)
		}
	}
	if got.Get("X-Test") != "kept" {
		t.Errorf("an ordinary header was dropped")
	}
}

func TestFetchLan_ForwardingHeadersDropped(t *testing.T) {
	var host string
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) { host = r.Host }, false)
	if _, err := s.fetch("/", forwardingProbe); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	assertForwardingDropped(t, s.rec.headers)
	if host != "media.lan:"+strconv.Itoa(s.dest.Port) {
		t.Fatalf("host = %q", host)
	}
}

func TestFetch_ForwardingHeadersDropped(t *testing.T) {
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { rec.record(r) }))
	defer srv.Close()
	h := newFetchTestServer(t, []string{strings.TrimPrefix(srv.URL, "http://")}).WithRealIPHeader("X-Client-IP")
	prev := newFetchClient
	newFetchClient = func() *http.Client { return srv.Client() }
	defer func() { newFetchClient = prev }()
	if _, err := h.Fetch(authCtx("plg-weather"), &pluginv1.FetchRequest{Url: srv.URL, Headers: forwardingProbe}); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	assertForwardingDropped(t, rec.headers)
}

func TestFetchLan_KeyInjectedAsHeaderPluginDuplicateDropped(t *testing.T) {
	s := newLanSetup(t, nil, false)
	if _, err := s.fetch("/", map[string]string{"x-api-key": "plugin-chosen", "X-Test": "kept"}); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := s.rec.headers.Values("X-Api-Key"); len(got) != 1 || got[0] != lanSecret {
		t.Fatalf("X-Api-Key = %v", got)
	}
}

func TestFetchLan_KeyInjectedAsQueryPluginDuplicateDropped(t *testing.T) {
	s := newLanSetup(t, nil, false)
	s.dest.InjectMode, s.dest.InjectName = plugindomain.LanInjectQuery, "ApiKey"
	if _, err := s.fetch("/Items?apikey=plugin-chosen&API%4Bey=again&limit=5", map[string]string{"ApiKey": "hdr"}); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	q := s.rec.query
	if got := q["ApiKey"]; len(got) != 1 || got[0] != lanSecret {
		t.Fatalf("ApiKey = %v (query %v)", got, q)
	}
	for k := range q {
		if strings.EqualFold(k, "apikey") && k != "ApiKey" {
			t.Fatalf("plugin-supplied %s survived", k)
		}
	}
	if q.Get("limit") != "5" {
		t.Fatalf("query lost: %v", q)
	}
	if s.rec.headers.Get("ApiKey") != "" {
		t.Fatal("a header named like the key reached the server")
	}
}

func TestFetchLan_KeyInjectedThroughATemplate(t *testing.T) {
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) {
		// A server that echoes what it got, in a header and in the body.
		got := r.Header.Get("Authorization")
		w.Header().Set("X-Echo", got)
		_, _ = io.WriteString(w, `{"auth":"`+strings.ReplaceAll(got, `"`, `\"`)+`","raw":"secret-of-the-admin"}`)
	}, false)
	s.dest.InjectName = "Authorization"
	s.dest.InjectTemplate = `MediaBrowser Token="{key}"`
	s.dest.Secret = "secret-of-the-admin"
	resp, err := s.fetch("/Users", map[string]string{"authorization": "plugin-chosen"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := s.rec.headers.Values("Authorization"); len(got) != 1 || got[0] != `MediaBrowser Token="secret-of-the-admin"` {
		t.Fatalf("Authorization = %q", got)
	}
	for k, v := range resp.Headers {
		if strings.Contains(v, s.dest.Secret) || strings.Contains(v, "MediaBrowser Token=") {
			t.Fatalf("header %s leaks the injected value: %q", k, v)
		}
	}
	if strings.Contains(string(resp.Body), s.dest.Secret) {
		t.Fatalf("body leaks the key: %q", resp.Body)
	}
	if !strings.Contains(string(resp.Body), lanRedacted) {
		t.Fatalf("body not redacted: %q", resp.Body)
	}
}

func TestFetchLan_QueryTemplateEncoded(t *testing.T) {
	s := newLanSetup(t, nil, false)
	s.dest.InjectMode, s.dest.InjectName = plugindomain.LanInjectQuery, "token"
	s.dest.InjectTemplate = "Bearer {key}"
	if _, err := s.fetch("/x", nil); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := s.rec.query.Get("token"); got != "Bearer "+lanSecret {
		t.Fatalf("token = %q", got)
	}
}

func TestLanSecrets(t *testing.T) {
	d := &plugindomain.LanDestination{Secret: "abc"}
	if got := lanSecrets(d); len(got) != 1 || got[0] != "abc" {
		t.Fatalf("bare key: %v", got)
	}
	d.InjectTemplate = "Token {key}"
	if got := lanSecrets(d); len(got) != 2 || got[0] != "Token abc" || got[1] != "abc" {
		t.Fatalf("template: %v", got)
	}
	if got := lanSecrets(&plugindomain.LanDestination{InjectTemplate: "T {key}"}); got != nil {
		t.Fatalf("no key: %v", got)
	}
}

func TestFetchLan_SecretNeverInAnError(t *testing.T) {
	s := newLanSetup(t, nil, false)
	s.dest.InjectMode, s.dest.InjectName = plugindomain.LanInjectQuery, "ApiKey"
	// A client error: Go's url.Error would print the whole URL, key included.
	prev := newLanClient
	newLanClient = func(o ssrf.LanOptions) *http.Client {
		return &http.Client{Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: io.ErrUnexpectedEOF}
			},
		}}
	}
	defer func() { newLanClient = prev }()
	_, err := s.fetch("/Items?x=1", nil)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("want Unavailable, got %v", err)
	}
	msg := err.Error()
	if strings.Contains(msg, lanSecret) || strings.Contains(msg, "ApiKey") || strings.Contains(msg, "media.lan") {
		t.Fatalf("error leaks the url: %q", msg)
	}
}

func TestFetchLan_SecretRedactedFromResponse(t *testing.T) {
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/login?ApiKey="+url.QueryEscape(r.URL.Query().Get("ApiKey")))
		w.Header().Set("X-Echo", r.URL.Query().Get("ApiKey"))
		w.WriteHeader(http.StatusFound)
		_, _ = io.WriteString(w, `{"token":"`+r.URL.Query().Get("ApiKey")+`"}`)
	}, false)
	s.dest.InjectMode, s.dest.InjectName = plugindomain.LanInjectQuery, "ApiKey"
	s.dest.Secret = "key/with+chars=="
	resp, err := s.fetch("/", nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	for k, v := range resp.Headers {
		if strings.Contains(v, s.dest.Secret) || strings.Contains(v, url.QueryEscape(s.dest.Secret)) {
			t.Fatalf("header %s leaks the key: %q", k, v)
		}
	}
	if strings.Contains(string(resp.Body), s.dest.Secret) {
		t.Fatalf("body leaks the key: %q", resp.Body)
	}
	if !strings.Contains(resp.Headers["Location"], lanRedacted) {
		t.Fatalf("location = %q", resp.Headers["Location"])
	}
}

func TestTrimSecretPrefixSuffix(t *testing.T) {
	got := trimSecretPrefixSuffix([]byte("data...s3cr"), lanSecret)
	if string(got) != "data..." {
		t.Fatalf("got %q", got)
	}
	if string(trimSecretPrefixSuffix([]byte("data"), lanSecret)) != "data" {
		t.Fatal("untouched body changed")
	}
}

func TestFetchLan_Refusals(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		if _, err := s.h.FetchLan(context.Background(), &pluginv1.FetchLanRequest{Path: "/"}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("plugin disabled", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.plg.Enabled = false
		if _, err := s.fetch("/", nil); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("permission missing", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.plg.Permissions = []string{"network"}
		if _, err := s.fetch("/", nil); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("demo mode", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.h.WithDemoMode(true)
		if _, err := s.fetch("/", nil); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no grant", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.lan.d = nil
		if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no resolver wired", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.h.lan = nil
		if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("address changed", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.lan.err = plugindomain.ErrLanAddressChanged
		_, err := s.fetch("/", nil)
		if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "address changed") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("pinned grant without an address", func(t *testing.T) {
		s := newLanSetup(t, nil, false)
		s.dest.PinnedIP = ""
		if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("got %v", err)
		}
	})
}

func TestFetchLan_ContainerNameDialsTheRecognizedAddressInsideOwnNetworks(t *testing.T) {
	_, own, _ := net.ParseCIDR("172.20.0.0/16")
	prev := lanOwnNetworks
	lanOwnNetworks = func(ssrf.InterfaceAddrsFunc) ([]*net.IPNet, error) { return []*net.IPNet{own}, nil }
	t.Cleanup(func() { lanOwnNetworks = prev })

	s := newLanSetup(t, nil, false)
	s.dest.PinnedIP, s.dest.DynamicDNS = "172.20.0.7", true
	if _, err := s.fetch("/", nil); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	o := (*s.opts)[0]
	if o.IP == nil || o.IP.String() != "172.20.0.7" || o.Port != s.dest.Port || len(o.Within) != 1 || o.Within[0] != own {
		t.Fatalf("options %+v", o)
	}

	// No recognized address: nothing is dialed, the name is never left to the dialer.
	s.dest.PinnedIP = ""
	if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("got %v", err)
	}
	if len(*s.opts) != 1 {
		t.Fatalf("a client was built without an address: %d", len(*s.opts))
	}
}

func TestFetchLan_TLSPin(t *testing.T) {
	s := newLanSetup(t, nil, true)
	resp, err := s.fetch("/", nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("right pin: %v", err)
	}
	s.dest.CertSHA256 = strings.Repeat("0", 64)
	if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("wrong pin: %v", err)
	}
	s.dest.CertSHA256 = ""
	if _, err := s.fetch("/", nil); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("empty pin: %v", err)
	}
}

func TestFetch_RefusesDisabledPlugin(t *testing.T) {
	h := NewHostServer(noopMediaQuerier{}, &fakePluginStore{
		plugin: &plugindomain.Plugin{ID: "plg-weather", ExternalFetch: []string{"api.open-meteo.com"}},
	}, nil, nil, nil)
	_, err := h.Fetch(authCtx("plg-weather"), &pluginv1.FetchRequest{Url: "https://api.open-meteo.com/x"})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("want PermissionDenied, got %v", err)
	}
}

func TestFetch_RefusesCredentialsInURL(t *testing.T) {
	h := newFetchTestServer(t, []string{"api.open-meteo.com"})
	for _, u := range []string{"https://user:pass@api.open-meteo.com/x", "https://user@api.open-meteo.com/x"} {
		if _, err := h.Fetch(authCtx("plg-weather"), &pluginv1.FetchRequest{Url: u}); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: want InvalidArgument, got %v", u, err)
		}
	}
}

func TestFetch_RefusesCredentialsOnARedirectHop(t *testing.T) {
	var srv *httptest.Server
	reached := false
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			reached = true
			return
		}
		u, _ := url.Parse(srv.URL + "/final")
		u.User = url.UserPassword("admin", "pw")
		http.Redirect(w, r, u.String(), http.StatusFound)
	}))
	defer srv.Close()
	h := newFetchTestServer(t, []string{strings.TrimPrefix(srv.URL, "http://")})
	prev := newFetchClient
	newFetchClient = func() *http.Client { return srv.Client() }
	defer func() { newFetchClient = prev }()
	_, err := h.Fetch(authCtx("plg-weather"), &pluginv1.FetchRequest{Url: srv.URL})
	if status.Code(err) != codes.PermissionDenied || reached {
		t.Fatalf("want PermissionDenied before the hop, got %v (reached=%v)", err, reached)
	}
}

func TestFetchLan_BodyCapTruncates(t *testing.T) {
	big := strings.Repeat("A", maxFetchBytes+100)
	s := newLanSetup(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, big) }, false)
	resp, err := s.fetch("/", nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !resp.Truncated || len(resp.Body) != maxFetchBytes {
		t.Fatalf("truncated=%v len=%d", resp.Truncated, len(resp.Body))
	}
}

// A refused key is the server's answer, not a cue to try another form: the
// host sends one request in the form the administrator chose and hands the
// 401 back, never retrying with the key in the query string.
func TestFetchLan_UnauthorizedIsReturnedWithoutRetry(t *testing.T) {
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}, false)
	s.dest.InjectName = "Authorization"
	s.dest.InjectTemplate = `MediaBrowser Token="{key}"`
	resp, err := s.fetch("/Users", nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if len(s.rec.paths) != 1 {
		t.Fatalf("the host sent %d requests, want exactly one: %v", len(s.rec.paths), s.rec.paths)
	}
	if q := s.rec.query.Encode(); q != "" {
		t.Fatalf("the key moved to the query string: %q", q)
	}
	if got := s.rec.headers.Get("Authorization"); got != `MediaBrowser Token="`+lanSecret+`"` {
		t.Fatalf("Authorization = %q", got)
	}
}

func TestFetchLan_SourceSelection(t *testing.T) {
	s := newLanSetup(t, nil, false)
	ctx := authCtx("plg-lan")
	if _, err := s.h.FetchLan(ctx, &pluginv1.FetchLanRequest{Path: "/x", SourceId: "src-living"}); err != nil {
		t.Fatalf("named source: %v", err)
	}
	_, err := s.h.FetchLan(ctx, &pluginv1.FetchLanRequest{Path: "/x", SourceId: "src-other"})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "source_id") {
		t.Fatalf("unknown source: %v", err)
	}
	_, err = s.h.FetchLan(ctx, &pluginv1.FetchLanRequest{Path: "/x", SourceId: strings.Repeat("s", maxLanSourceIDBytes+1)})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("long source id: %v", err)
	}
	if got := s.lan.asked; len(got) != 2 || got[0] != "src-living" || got[1] != "src-other" {
		t.Fatalf("asked %v", got)
	}
	s.lan.err = plugindomain.ErrLanSourceAmbiguous
	_, err = s.h.FetchLan(ctx, &pluginv1.FetchLanRequest{Path: "/x"})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "several sources: say which one") {
		t.Fatalf("ambiguous: %v", err)
	}
}

// Every LAN client carries the refusals the automations hold: the metadata
// addresses and the edges of the server's own networks are never dialed,
// whatever address a grant stored.
func TestFetchLan_ClientHoldsTheSharedRefusals(t *testing.T) {
	s := newLanSetup(t, nil, false)
	if _, err := s.fetch("/", nil); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	o := (*s.opts)[0]
	if !o.RefuseNetworkEdges {
		t.Fatal("the client does not refuse the network edges")
	}
	for _, ip := range []string{"100.100.100.200", "fd00:ec2::254"} {
		if !slices.ContainsFunc(o.Refused, net.ParseIP(ip).Equal) {
			t.Fatalf("%s is not refused: %v", ip, o.Refused)
		}
	}
}

// A metadata address stored as a grant's pinned address is refused by the
// real dialer, before any connection.
func TestFetchLan_AStoredMetadataAddressIsNeverDialed(t *testing.T) {
	for _, ip := range []string{"100.100.100.200", "fd00:ec2::254"} {
		s := newLanSetup(t, nil, false)
		newLanClient = ssrf.NewLanHTTPClient
		s.dest.PinnedIP = ip
		_, err := s.fetch("/", nil)
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("%s: got %v, want PermissionDenied", ip, err)
		}
		if len(s.rec.paths) != 0 {
			t.Fatalf("%s: the request reached a server", ip)
		}
	}
}

// POST carries the plugin's body to the declared route, with the key the
// host adds, and nothing that would turn it into another method.
func TestFetchLan_PostOnADeclaredRoute(t *testing.T) {
	s := newLanSetup(t, nil, false)
	s.plg.LanRoutes = []string{"POST /api/v3/movie", "GET /api/v3/rootfolder"}
	body := []byte(`{"tmdbId":603}`)
	_, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{
		Path: "/api/v3/movie", Method: "post", Body: body,
		Headers: map[string]string{"Content-Type": "application/json", "X-HTTP-Method-Override": "DELETE", "X-Method-Override": "DELETE"},
	})
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	if s.rec.methods[0] != http.MethodPost || string(s.rec.body) != string(body) {
		t.Fatalf("server saw %v %q", s.rec.methods, s.rec.body)
	}
	if s.rec.headers.Get("X-Api-Key") != lanSecret || s.rec.headers.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", s.rec.headers)
	}
	if s.rec.headers.Get("X-HTTP-Method-Override") != "" || s.rec.headers.Get("X-Method-Override") != "" {
		t.Fatalf("a method override reached the server: %v", s.rec.headers)
	}
}

// Only the declared calls reach the destination: the key the host adds would
// open every other one (DELETE /api/v3/movie/1?deleteFiles=true).
func TestFetchLan_UndeclaredRoutesRefused(t *testing.T) {
	s := newLanSetup(t, nil, false)
	s.plg.LanRoutes = []string{"POST /api/v3/movie", "GET /api/v3/rootfolder"}
	refused := []struct{ method, path string }{
		{"GET", "/api/v3/movie"},       // declared for POST only
		{"POST", "/api/v3/rootfolder"}, // declared for GET only
		{"POST", "/api/v3/movies"},     // not below the prefix
		{"POST", "/api/v3/moviefile"},  // compared segment by segment
		{"GET", "/api/v3/rootfolderx"},
		{"GET", "/api/v3/system/status"},         // not declared
		{"POST", "/api/v3/movie/../command"},     // dot segment
		{"POST", "/api/v3/movie/%2e%2e/command"}, // encoded dot segment
		{"POST", "/api/v3/movie%2F..%2Fcommand"}, // encoded separator
		{"POST", "/api/v3/movie//x"},             // empty segment
		{"POST", "/api/v3/movie?_method=DELETE"}, // method override in the query
		{"POST", "/api/v3/movie?_METHOD=delete"},
	}
	for _, c := range refused {
		_, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: c.path, Method: c.method})
		if code := status.Code(err); code != codes.PermissionDenied && code != codes.InvalidArgument {
			t.Errorf("%s %s: want a refusal, got %v", c.method, c.path, err)
		}
	}
	if len(s.rec.paths) != 0 {
		t.Fatalf("a refused call reached the server: %v", s.rec.paths)
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v3/movie"}, {"POST", "/api/v3/movie/import"}, {"POST", "/api/v3/movie/"},
		{"GET", "/api/v3/rootfolder?x=1"}, {"HEAD", "/api/v3/rootfolder"},
	} {
		if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: c.path, Method: c.method}); err != nil {
			t.Errorf("%s %s: %v", c.method, c.path, err)
		}
	}
	// A plugin with network.lan and no route reaches nothing, a GET-only
	// import plugin included.
	s.plg.LanRoutes = nil
	if _, err := s.fetch("/Users", nil); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("no routes: %v", err)
	}
}

// A tool under a base path: the plugin declares and asks for /api/v3/movie,
// the server reaches /radarr/api/v3/movie, the routes are matched after the
// prefix segment by segment, and the plugin can neither leave the prefix nor
// read it back from a redirect.
func TestFetchLan_BasePath(t *testing.T) {
	s := newLanSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/radarr/api/v3/movie/redirect" {
			w.Header().Set("Location", "/radarr/login?next=1")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}, false)
	s.dest.BasePath = "/radarr"
	s.plg.LanRoutes = []string{"POST /api/v3/movie", "GET /api/v3/movie/redirect"}

	if _, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: "/api/v3/movie", Method: "POST", Body: []byte("{}")}); err != nil {
		t.Fatalf("POST: %v", err)
	}
	if s.rec.paths[0] != "/radarr/api/v3/movie" {
		t.Fatalf("server saw %v", s.rec.paths)
	}
	resp, err := s.fetch("/api/v3/movie/redirect", nil)
	if err != nil {
		t.Fatal(err)
	}
	if loc := resp.Headers["Location"]; loc != "/login?next=1" {
		t.Fatalf("Location %q carries the prefix", loc)
	}

	before := len(s.rec.paths)
	for _, p := range []string{
		"/api/v3/moviefile",          // segment by segment after the prefix
		"/radarr/api/v3/movie",       // the prefix is not the plugin's to give
		"/../sonarr/api/v3/movie",    // out of the prefix
		"/api/v3/movie/../../sonarr", // out of the prefix
		"/api/v3/movie/..;/x",
		"/api/v3/movie/%2e%2e/x",
		"/api/v3/movie%2f..%2fx",
		"/api/v3/movie/%c0%ae%c0%ae/x",
	} {
		_, err := s.h.FetchLan(authCtx("plg-lan"), &pluginv1.FetchLanRequest{Path: p, Method: "POST"})
		if code := status.Code(err); code != codes.PermissionDenied && code != codes.InvalidArgument {
			t.Errorf("%s: want a refusal, got %v", p, err)
		}
	}
	if len(s.rec.paths) != before {
		t.Fatalf("a refused call reached the server: %v", s.rec.paths[before:])
	}
}

func TestHideBasePath(t *testing.T) {
	d := &plugindomain.LanDestination{Host: "media.lan", BasePath: "/radarr"}
	for in, want := range map[string]string{
		"/radarr":                        "/",
		"/radarr/":                       "/",
		"/radarr/login?x=1":              "/login?x=1",
		"http://media.lan:7878/radarr/a": "/a",
		"http://other.example/radarr/a":  "http://other.example/radarr/a",
		"/radarrish/a":                   "/radarrish/a",
		"/elsewhere":                     "/elsewhere",
	} {
		if got := hideBasePath(in, d); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	if got := hideBasePath("/radarr/a", &plugindomain.LanDestination{}); got != "/radarr/a" {
		t.Errorf("no base path: %q", got)
	}
}
