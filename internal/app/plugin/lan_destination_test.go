package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

// memLanRepo keys its rows by "plugin/source".
type memLanRepo struct {
	mu   sync.Mutex
	rows map[string]plugin.LanDestination
}

func newMemLanRepo() *memLanRepo { return &memLanRepo{rows: map[string]plugin.LanDestination{}} }

func (r *memLanRepo) List(_ context.Context, pluginID string) ([]*plugin.LanDestination, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*plugin.LanDestination
	for _, d := range r.rows {
		if d.PluginID == pluginID {
			out = append(out, &d)
		}
	}
	slices.SortFunc(out, func(a, b *plugin.LanDestination) int { return strings.Compare(a.SourceID, b.SourceID) })
	return out, nil
}

func (r *memLanRepo) Get(_ context.Context, pluginID, sourceID string) (*plugin.LanDestination, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.rows[pluginID+"/"+sourceID]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &d, nil
}

func (r *memLanRepo) Upsert(_ context.Context, d *plugin.LanDestination) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[d.PluginID+"/"+d.SourceID] = *d
	return nil
}

func (r *memLanRepo) Delete(_ context.Context, pluginID, sourceID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.rows[pluginID+"/"+sourceID]
	delete(r.rows, pluginID+"/"+sourceID)
	return ok, nil
}

// one is the plugin's only source; the zero value when it has none.
func (r *memLanRepo) one(pluginID string) plugin.LanDestination {
	all, _ := r.List(context.Background(), pluginID)
	if len(all) != 1 {
		return plugin.LanDestination{}
	}
	return *all[0]
}

func (r *memLanRepo) has(pluginID string) bool {
	all, _ := r.List(context.Background(), pluginID)
	return len(all) > 0
}

type mapPlugins map[string]*plugin.Plugin

func (m mapPlugins) GetByID(_ context.Context, id string) (*plugin.Plugin, error) {
	if p, ok := m[id]; ok {
		return p, nil
	}
	return nil, shared.ErrNotFound
}

func selfSignedCert(t *testing.T, cn string) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type lanFixture struct {
	svc     *LanDestinationService
	repo    *memLanRepo
	answers map[string][]net.IP
	cert    *x509.Certificate
	probed  int
	docker  bool
	// reverse is what the reverse lookup answers, as Docker names a container.
	reverse map[string][]string
	revoked []string
}

func newLanFixture(t *testing.T, perms ...string) *lanFixture {
	t.Helper()
	if perms == nil {
		perms = []string{plugin.PermissionNetworkLAN}
	}
	f := &lanFixture{
		repo:    newMemLanRepo(),
		answers: map[string][]net.IP{"media.lan": {net.ParseIP("192.168.1.20")}},
		cert:    selfSignedCert(t, "media"),
	}
	plugins := mapPlugins{"plg-1": {ID: "plg-1", Permissions: perms, Enabled: true}}
	f.svc = NewLanDestinationService(plugins, f.repo,
		LanWithResolver(func(_ context.Context, host string) ([]net.IP, error) {
			if ips, ok := f.answers[host]; ok {
				return ips, nil
			}
			return nil, errors.New("no such host")
		}),
		LanWithProber(func(_ context.Context, tg LanProbeTarget) (*x509.Certificate, error) {
			f.probed++
			if tg.Scheme == "https" {
				return f.cert, nil
			}
			return nil, nil
		}),
		LanWithDockerDNS(func() bool { return f.docker }),
		LanWithReverseResolver(func(_ context.Context, addr string) ([]string, error) {
			if names, ok := f.reverse[addr]; ok {
				return names, nil
			}
			return nil, errors.New("no such host")
		}),
		LanWithInterfaceAddrs(func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("172.17.0.3"), Mask: net.CIDRMask(16, 32)}}, nil
		}),
		LanWithAutoRevokeHook(func(_ context.Context, d *plugin.LanDestination, reason string) {
			f.revoked = append(f.revoked, d.PluginID+": "+reason)
		}),
	)
	return f
}

// set is Set on the plugin's single source: it names the existing source,
// if any (a change), and gives a new one a label.
func (f *lanFixture) set(in LanSetInput) (*LanSetResult, error) {
	if in.SourceID == "" {
		if d := f.repo.one(in.PluginID); d.SourceID != "" {
			in.SourceID = d.SourceID
		} else if in.Revoke {
			in.SourceID = "src-none"
		}
	}
	if in.Label == "" && in.SourceID == "" {
		in.Label = "Media"
	}
	return f.svc.Set(context.Background(), in)
}

func (f *lanFixture) grantHTTPS(t *testing.T, secret string) {
	t.Helper()
	_, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "header", InjectName: "X-Api-Key",
		Secret: secret, ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert), ActorID: "u1",
	})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
}

func TestLanSet_RefusedWithoutPermission(t *testing.T) {
	f := newLanFixture(t, "network")
	_, err := f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"})
	if !errors.Is(err, ErrLanPermissionMissing) {
		t.Fatalf("want ErrLanPermissionMissing, got %v", err)
	}
	if _, err := f.svc.Probe(context.Background(), "plg-1", "http://media.lan:8096"); !errors.Is(err, ErrLanPermissionMissing) {
		t.Fatalf("probe without permission: %v", err)
	}
	if len(f.repo.rows) != 0 {
		t.Fatal("a row was written")
	}
}

func TestLanSet_GrantStoresPinnedDestination(t *testing.T) {
	f := newLanFixture(t)
	f.grantHTTPS(t, "key-123456")
	d := f.repo.one("plg-1")
	if d.PinnedIP != "192.168.1.20" || d.Port != 8920 || d.Scheme != "https" || d.CertSHA256 != ssrf.SPKISHA256(f.cert) || d.Secret != "key-123456" || d.GrantedBy != "u1" {
		t.Fatalf("stored %+v", d)
	}
}

func TestLanSet_IPChangedSinceConfirmation(t *testing.T) {
	f := newLanFixture(t)
	_, err := f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.99"})
	if !errors.Is(err, ErrLanIPChanged) {
		t.Fatalf("want ErrLanIPChanged, got %v", err)
	}
	_, err = f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096"})
	if !errors.Is(err, ErrLanIPChanged) {
		t.Fatalf("empty confirmation: want ErrLanIPChanged, got %v", err)
	}
}

func TestLanSet_FingerprintDifferentFromConfirmed(t *testing.T) {
	f := newLanFixture(t)
	_, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", ConfirmedIP: "192.168.1.20",
		ConfirmedCertSHA256: strings.Repeat("ab", 32),
	})
	if !errors.Is(err, ErrLanCertChanged) {
		t.Fatalf("want ErrLanCertChanged, got %v", err)
	}
	_, err = f.set(LanSetInput{PluginID: "plg-1", URL: "https://media.lan:8920", ConfirmedIP: "192.168.1.20"})
	if !errors.Is(err, ErrLanCertChanged) {
		t.Fatalf("empty fingerprint: want ErrLanCertChanged, got %v", err)
	}
}

func TestLanSet_SecretKeptOnlyForTheSameEndpoint(t *testing.T) {
	f := newLanFixture(t)
	f.grantHTTPS(t, "key-123456")

	// Same endpoint, empty secret, another header name: the key stays.
	_, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "query", InjectName: "ApiKey",
		ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if err != nil {
		t.Fatalf("same endpoint: %v", err)
	}
	if got := f.repo.one("plg-1").Secret; got != "key-123456" {
		t.Fatalf("secret = %q, want kept", got)
	}

	// Another port: the stored key is dropped, so a mode needing it fails.
	_, err = f.set(LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8921", InjectMode: "header", InjectName: "X-Api-Key",
		ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if !errors.Is(err, ErrLanSecretRequired) {
		t.Fatalf("want ErrLanSecretRequired, got %v", err)
	}
	// Another address with no key needed: stored without the old key.
	f.answers["media.lan"] = []net.IP{net.ParseIP("192.168.1.30")}
	res, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", ConfirmedIP: "192.168.1.30", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	if res.Action != LanActionChange {
		t.Fatalf("action = %q", res.Action)
	}
	if got := f.repo.one("plg-1").Secret; got != "" {
		t.Fatalf("secret survived a destination change: %q", got)
	}
}

func TestLanSet_Revoke(t *testing.T) {
	f := newLanFixture(t)
	f.grantHTTPS(t, "key-123456")
	res, err := f.set(LanSetInput{PluginID: "plg-1", Revoke: true})
	if err != nil || res.Action != LanActionRevoke || res.Previous == nil {
		t.Fatalf("revoke: %+v %v", res, err)
	}
	if f.repo.has("plg-1") {
		t.Fatal("row survived the revoke")
	}
	res, err = f.set(LanSetInput{PluginID: "plg-1", Revoke: true})
	if err != nil || res.Action != "" {
		t.Fatalf("second revoke: %+v %v", res, err)
	}
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); !errors.Is(err, ErrLanNotGranted) {
		t.Fatalf("fetch after revoke: %v", err)
	}
}

func TestLanSet_Validations(t *testing.T) {
	f := newLanFixture(t)
	f.answers["loop.lan"] = []net.IP{net.ParseIP("127.0.0.1")}
	f.answers["self.lan"] = []net.IP{net.ParseIP("172.17.0.3")}
	cases := []struct {
		name string
		in   LanSetInput
		want error
	}{
		{"credentials", LanSetInput{URL: "http://a:b@media.lan:8096", ConfirmedIP: "192.168.1.20"}, ErrLanInvalidURL},
		{"base path with a dot segment", LanSetInput{URL: "http://media.lan:8096/radarr/..", ConfirmedIP: "192.168.1.20"}, ErrLanInvalidURL},
		{"query", LanSetInput{URL: "http://media.lan:8096?a=1", ConfirmedIP: "192.168.1.20"}, ErrLanInvalidURL},
		{"scheme", LanSetInput{URL: "ftp://media.lan", ConfirmedIP: "192.168.1.20"}, ErrLanInvalidURL},
		{"port", LanSetInput{URL: "http://media.lan:70000", ConfirmedIP: "192.168.1.20"}, ErrLanInvalidURL},
		{"loopback", LanSetInput{URL: "http://loop.lan:8096", ConfirmedIP: "127.0.0.1"}, ErrLanAddressRefused},
		{"own address", LanSetInput{URL: "http://self.lan:8096", ConfirmedIP: "172.17.0.3"}, ErrLanAddressRefused},
		{"link-local literal", LanSetInput{URL: "http://169.254.169.254", ConfirmedIP: "169.254.169.254"}, ErrLanAddressRefused},
		{"unresolvable", LanSetInput{URL: "http://nowhere.lan", ConfirmedIP: "1.2.3.4"}, ErrLanResolveFailed},
		{"bad header name", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "X Api", Secret: "k"}, ErrLanInvalidInject},
		{"reserved header name", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "Host", Secret: "k"}, ErrLanInvalidInject},
		{"forwarding header name", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "X-Forwarded-For", Secret: "k"}, ErrLanInvalidInject},
		{"bad query key", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "query", InjectName: "a&b", Secret: "k"}, ErrLanInvalidInject},
		{"unknown mode", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "cookie", InjectName: "k", Secret: "k"}, ErrLanInvalidInject},
		{"missing secret", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "X-Api-Key"}, ErrLanSecretRequired},
		{"secret with newline", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "X-Api-Key", Secret: "a\r\nX-Evil: 1"}, ErrLanSecretInvalid},
		{"template without placeholder", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "Authorization", InjectTemplate: "MediaBrowser", Secret: "k"}, ErrLanInvalidTemplate},
		{"template with two placeholders", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "Authorization", InjectTemplate: "{key} {key}", Secret: "k"}, ErrLanInvalidTemplate},
		{"template with newline", LanSetInput{URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "Authorization", InjectTemplate: "{key}\r\nX-Evil: 1", Secret: "k"}, ErrLanInvalidTemplate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.PluginID = "plg-1"
			if _, err := f.set(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if len(f.repo.rows) != 0 {
		t.Fatal("a refused Set wrote a row")
	}
}

func TestLanSet_TemplateStoredAndHandedToTheBroker(t *testing.T) {
	f := newLanFixture(t)
	_, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20",
		InjectMode: "header", InjectName: "Authorization", InjectTemplate: `MediaBrowser Token="{key}"`, Secret: "key-123456",
	})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if d := f.repo.one("plg-1"); d.InjectTemplate != `MediaBrowser Token="{key}"` {
		t.Fatalf("stored %+v", d)
	}
	d, err := f.svc.ResolveForFetch(context.Background(), "plg-1", "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := d.InjectValue(d.Secret); got != `MediaBrowser Token="key-123456"` {
		t.Fatalf("injected %q", got)
	}
	// No template: the bare key.
	if _, err := f.set(LanSetInput{
		PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20",
		InjectMode: "query", InjectName: "X-Plex-Token",
	}); err != nil {
		t.Fatalf("change: %v", err)
	}
	if d := f.repo.one("plg-1"); d.InjectTemplate != plugin.LanInjectKeyPlaceholder || d.Secret != "key-123456" {
		t.Fatalf("stored %+v", d)
	}
}

func TestLanSet_PlainHTTPNeedsNoCertificate(t *testing.T) {
	f := newLanFixture(t)
	res, err := f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"})
	if err != nil || res.Action != LanActionGrant {
		t.Fatalf("grant: %+v %v", res, err)
	}
	if d := f.repo.one("plg-1"); d.CertSHA256 != "" || d.InjectMode != plugin.LanInjectNone {
		t.Fatalf("stored %+v", d)
	}
	p, err := f.svc.Probe(context.Background(), "plg-1", "http://media.lan:8096")
	if err != nil || !p.PlainHTTP || !p.Reachable || p.ResolvedIP != "192.168.1.20" {
		t.Fatalf("probe: %+v %v", p, err)
	}
}

func TestLanProbe_HTTPSReadsTheKey(t *testing.T) {
	f := newLanFixture(t)
	p, err := f.svc.Probe(context.Background(), "plg-1", "https://media.lan:8920/")
	if err != nil {
		t.Fatal(err)
	}
	if p.CertSHA256 != ssrf.SPKISHA256(f.cert) || !strings.Contains(p.CertSubject, "media") || p.CertNotAfter.IsZero() || p.PlainHTTP {
		t.Fatalf("probe: %+v", p)
	}
	if len(f.repo.rows) != 0 {
		t.Fatal("probe stored something")
	}
}

func TestLan_DockerEmbeddedDNSIsDynamic(t *testing.T) {
	f := newLanFixture(t)
	f.docker = true
	f.answers["jellyfin"] = []net.IP{net.ParseIP("172.17.0.7")}
	f.reverse = map[string][]string{"172.17.0.3": {"evey.media_default."}, "172.17.0.7": {"jellyfin.media_default."}, "172.17.0.9": {"Jellyfin.media_default."}}
	p, err := f.svc.Probe(context.Background(), "plg-1", "http://jellyfin:8096")
	if err != nil || !p.Dynamic {
		t.Fatalf("probe: %+v %v", p, err)
	}
	if _, err = f.set(LanSetInput{PluginID: "plg-1", URL: "http://jellyfin:8096"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	d := f.repo.one("plg-1")
	if !d.DynamicDNS || d.PinnedIP != "" {
		t.Fatalf("stored %+v", d)
	}
	// A dotted name is never dynamic, even behind Docker's DNS.
	if p, _ := f.svc.Probe(context.Background(), "plg-1", "http://media.lan:8096"); p.Dynamic {
		t.Fatal("dotted name treated as dynamic")
	}
	// The container answering moves: still reachable, no address_changed, and
	// the broker is handed the address recognized for this request.
	f.answers["jellyfin"] = []net.IP{net.ParseIP("172.17.0.9")}
	got, err := f.svc.ResolveForFetch(context.Background(), "plg-1", "")
	if err != nil || got.PinnedIP != "172.17.0.9" {
		t.Fatalf("dynamic fetch: %+v %v", got, err)
	}
	if d := f.repo.one("plg-1"); d.PinnedIP != "" {
		t.Fatalf("the recognized address was stored: %+v", d)
	}
}

// Docker's embedded DNS forwards the names it does not know: a single-label
// name the upstream resolver answers is no container, so it is pinned and
// confirmed like any name, and a move is refused.
func TestLan_SingleLabelNameAnsweredUpstreamIsPinned(t *testing.T) {
	f := newLanFixture(t)
	f.docker = true
	f.answers["nas"] = []net.IP{net.ParseIP("172.17.0.30")}
	f.reverse = map[string][]string{"172.17.0.3": {"evey.media_default."}, "172.17.0.30": {"other.media_default."}, "192.168.1.30": nil}
	for _, ip := range []string{"172.17.0.30", "192.168.1.30"} {
		f.answers["nas"] = []net.IP{net.ParseIP(ip)}
		p, err := f.svc.Probe(context.Background(), "plg-1", "http://nas:8096")
		if err != nil || p.Dynamic {
			t.Fatalf("%s: probe %+v %v", ip, p, err)
		}
	}
	f.answers["nas"] = []net.IP{net.ParseIP("172.17.0.30")}
	in := LanSetInput{PluginID: "plg-1", URL: "http://nas:8096", InjectMode: "header", InjectName: "X-Api-Key", Secret: "k"}
	if _, err := f.set(in); !errors.Is(err, ErrLanIPChanged) {
		t.Fatalf("saved without a confirmed address: %v", err)
	}
	in.ConfirmedIP = "172.17.0.30"
	if _, err := f.set(in); err != nil {
		t.Fatalf("set: %v", err)
	}
	if d := f.repo.one("plg-1"); d.DynamicDNS || d.PinnedIP != "172.17.0.30" {
		t.Fatalf("stored %+v", d)
	}
	f.svc.cache = map[string]lanCacheEntry{}
	f.answers["nas"] = []net.IP{net.ParseIP("172.17.0.31")}
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); !errors.Is(err, ErrLanAddressChanged) {
		t.Fatalf("a moved name was handed to the broker: %v", err)
	}
}

// Docker forwards upstream the reverse lookup of an address it does not
// know: an upstream answer carrying the typed name, without the network part
// Docker gives the server's own address, names no container.
func TestLan_ReverseAnswerFromUpstreamIsNoContainer(t *testing.T) {
	f := newLanFixture(t)
	f.docker = true
	f.answers["nas"] = []net.IP{net.ParseIP("172.17.0.30")}
	for _, upstream := range [][]string{{"nas."}, {"nas.lan."}, {"nas.media_default.lan."}, {"nas.other_default."}} {
		f.reverse = map[string][]string{"172.17.0.3": {"evey.media_default."}, "172.17.0.30": upstream}
		p, err := f.svc.Probe(context.Background(), "plg-1", "http://nas:8096")
		if err != nil || p.Dynamic {
			t.Fatalf("%v: probe %+v %v", upstream, p, err)
		}
	}
	// Without a reverse answer for the server's own address, nothing is a container.
	f.reverse = map[string][]string{"172.17.0.30": {"nas.media_default."}}
	if p, err := f.svc.Probe(context.Background(), "plg-1", "http://nas:8096"); err != nil || p.Dynamic {
		t.Fatalf("no own name: probe %+v %v", p, err)
	}
	f.reverse = map[string][]string{"172.17.0.3": {"evey.media_default."}, "172.17.0.30": {"nas.media_default."}}
	if p, err := f.svc.Probe(context.Background(), "plg-1", "http://nas:8096"); err != nil || !p.Dynamic {
		t.Fatalf("container: probe %+v %v", p, err)
	}
}

// A grant stored as a container name before the reverse check, whose name
// Docker does not name so, is refused and shown as to confirm again.
func TestLan_StoredContainerNameNoLongerRecognized(t *testing.T) {
	f := newLanFixture(t)
	f.docker = true
	f.answers["nas"] = []net.IP{net.ParseIP("172.17.0.31")}
	if err := f.repo.Upsert(context.Background(), &plugin.LanDestination{
		PluginID: "plg-1", SourceID: "src-1", Label: "Media", Scheme: "http", Host: "nas", Port: 8096, DynamicDNS: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); !errors.Is(err, ErrLanAddressChanged) {
		t.Fatalf("got %v", err)
	}
	v, err := f.svc.Get(context.Background(), "plg-1", "src-1")
	if err != nil || !v.AddressChanged || v.CurrentIP != "172.17.0.31" {
		t.Fatalf("view %+v %v", v, err)
	}
}

func TestLan_AddressChangedAfterGrant(t *testing.T) {
	f := newLanFixture(t)
	if _, err := f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); err != nil {
		t.Fatalf("fetch before move: %v", err)
	}
	f.answers["media.lan"] = []net.IP{net.ParseIP("192.168.1.50")}
	v, err := f.svc.Get(context.Background(), "plg-1", f.repo.one("plg-1").SourceID)
	if err != nil {
		t.Fatal(err)
	}
	if !v.AddressChanged || v.CurrentIP != "192.168.1.50" || !v.PermissionDeclared {
		t.Fatalf("view %+v", v)
	}
	// Get refreshed the cache, so the broker sees the move at once.
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); !errors.Is(err, ErrLanAddressChanged) {
		t.Fatalf("fetch after move: %v", err)
	}
	// A name that stops resolving fails closed too.
	delete(f.answers, "media.lan")
	f.svc.cache = map[string]lanCacheEntry{}
	if _, err := f.svc.ResolveForFetch(context.Background(), "plg-1", ""); !errors.Is(err, ErrLanAddressChanged) {
		t.Fatalf("fetch with no answer: %v", err)
	}
}

func TestLan_RevokeOnPermissionChange(t *testing.T) {
	f := newLanFixture(t)
	f.grantHTTPS(t, "key-123456")
	ctx := context.Background()
	same := []string{plugin.PermissionNetworkLAN, "api.library"}
	if removed, err := f.svc.RevokeOnPermissionChange(ctx, "plg-1", same, []string{"api.library", plugin.PermissionNetworkLAN}, "update to 1.1.0"); err != nil || removed {
		t.Fatalf("same set (reordered): removed=%v err=%v", removed, err)
	}
	if removed, err := f.svc.RevokeOnPermissionChange(ctx, "plg-1", same, append(same, "media.files"), "update to 1.1.0"); err != nil || !removed {
		t.Fatalf("added permission: removed=%v err=%v", removed, err)
	}
	if f.repo.has("plg-1") {
		t.Fatal("grant survived a permission change")
	}
	if len(f.revoked) != 1 || !strings.Contains(f.revoked[0], "update to 1.1.0") {
		t.Fatalf("audit hook: %v", f.revoked)
	}
	f.grantHTTPS(t, "key-123456")
	if removed, _ := f.svc.RevokeOnPermissionChange(ctx, "plg-1", same, []string{plugin.PermissionNetworkLAN}, "update"); !removed {
		t.Fatal("removed permission kept the grant")
	}
}

// The plugins refuse what the automations refuse: the network and broadcast
// address of the server's own networks and the cloud metadata services, at
// the save and at the probe, before anything is dialed.
func TestLan_RefusesTheAutomationsRefusals(t *testing.T) {
	f := newLanFixture(t)
	f.answers["network.lan"] = []net.IP{net.ParseIP("172.17.0.0")}
	f.answers["broadcast.lan"] = []net.IP{net.ParseIP("172.17.255.255")}
	f.answers["alibaba.lan"] = []net.IP{net.ParseIP("100.100.100.200")}
	f.answers["ec2v6.lan"] = []net.IP{net.ParseIP("fd00:ec2::254")}
	for _, host := range []string{"metadata.google.internal", "metadata", "instance-data"} {
		f.answers[host] = []net.IP{net.ParseIP("192.168.1.30")}
	}
	cases := map[string]string{
		"network address":   "http://network.lan:8096",
		"broadcast address": "http://broadcast.lan:8096",
		"network literal":   "http://172.17.0.0:8096",
		"metadata IPv4":     "http://alibaba.lan",
		"metadata literal":  "http://100.100.100.200",
		"metadata IPv6":     "http://ec2v6.lan",
		"metadata IPv6 lit": "http://[fd00:ec2::254]",
		"GCE name":          "http://metadata.google.internal",
		"short name":        "http://metadata:8096",
		"instance-data":     "http://instance-data",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := f.set(LanSetInput{PluginID: "plg-1", URL: raw, ConfirmedIP: "192.168.1.30"}); !errors.Is(err, ErrLanAddressRefused) {
				t.Fatalf("save: got %v, want ErrLanAddressRefused", err)
			}
			if _, err := f.svc.Probe(context.Background(), "plg-1", raw); !errors.Is(err, ErrLanAddressRefused) {
				t.Fatalf("probe: got %v, want ErrLanAddressRefused", err)
			}
		})
	}
	if len(f.repo.rows) != 0 || f.probed != 0 {
		t.Fatalf("a refused destination was stored (%d) or probed (%d)", len(f.repo.rows), f.probed)
	}
	// The same server's hosts stay granted.
	if _, err := f.set(LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"}); err != nil {
		t.Fatalf("a host address was refused: %v", err)
	}
}

// The probe dials through the refusals too: an address handed to it that the
// save would refuse is never connected to.
func TestLan_NetworkProbeRefusesBeforeDialing(t *testing.T) {
	f := newLanFixture(t)
	for _, ip := range []string{"100.100.100.200", "fd00:ec2::254", "172.17.0.0", "172.17.255.255"} {
		_, err := f.svc.networkProbe(context.Background(), LanProbeTarget{Scheme: "http", Host: ip, IP: net.ParseIP(ip), Port: 8096})
		if !errors.Is(err, ssrf.ErrLanRefused) {
			t.Errorf("%s: got %v, want ssrf.ErrLanRefused", ip, err)
		}
	}
}

// A tool that answers under a path of its host (a Radarr with a URL base,
// Mediarium's /radarr): the administrator types it after the port, the
// server stores it normalized, and refuses what a server could read as
// another path, as it does for a plugin's own path.
func TestLanSet_BasePath(t *testing.T) {
	f := newLanFixture(t)
	key := LanSetInput{PluginID: "plg-1", ConfirmedIP: "192.168.1.20", InjectMode: "header", InjectName: "X-Api-Key", Secret: "key-123456"}

	for _, bad := range []string{
		"/radarr/..", "/radarr/../sonarr", "/a/..;/b", "/a/.;x/b", "/%2e%2e/x", "/a%2fb", "/a%2Fb", "/a%5cb", "/a%2e",
		"/%c0%ae%c0%ae", "/%C1%9C", "/a//b", "/./a", "/a?x=1", "/a#frag", "/a%zz", "/a@b",
	} {
		in := key
		in.URL = "http://media.lan:8096" + bad
		if _, err := f.set(in); !errors.Is(err, ErrLanInvalidURL) {
			t.Errorf("base path %q: got %v", bad, err)
		}
	}
	in := key
	in.URL = "http://u:p@media.lan:8096/radarr"
	if _, err := f.set(in); !errors.Is(err, ErrLanInvalidURL) {
		t.Errorf("credentials: got %v", err)
	}
	if len(f.repo.rows) != 0 {
		t.Fatal("a refused base path wrote a row")
	}

	in = key
	in.URL = "http://media.lan:8096/radarr/"
	if _, err := f.set(in); err != nil {
		t.Fatal(err)
	}
	if d := f.repo.one("plg-1"); d.BasePath != "/radarr" || d.Port != 8096 || d.Host != "media.lan" {
		t.Fatalf("stored %+v", d)
	}

	// Another base path is another tool: its key is typed again.
	in = key
	in.Secret = ""
	in.URL = "http://media.lan:8096/sonarr"
	if _, err := f.set(in); !errors.Is(err, ErrLanSecretRequired) {
		t.Fatalf("base path changed, key kept: %v", err)
	}
	// The same base path keeps it.
	in.URL = "http://media.lan:8096/radarr"
	if _, err := f.set(in); err != nil {
		t.Fatalf("same base path: %v", err)
	}
}

func TestParseLanURL_BasePath(t *testing.T) {
	for raw, want := range map[string]string{
		"http://media.lan:8096":             "",
		"http://media.lan:8096/":            "",
		"http://media.lan:8096/radarr":      "/radarr",
		"http://media.lan:8096/radarr/":     "/radarr",
		"http://media.lan:8096/apps/radarr": "/apps/radarr",
	} {
		u, err := ParseLanURL(raw)
		if err != nil || u.BasePath != want {
			t.Errorf("%s: %q %v, want %q", raw, u.BasePath, err, want)
		}
	}
}
