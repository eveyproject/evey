package plugin

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/landest"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// Refusals of the LAN destination service. Each maps to one translated
// admin error; none of them carries the secret.
var (
	ErrLanPermissionMissing = errors.New("plugin does not declare the network.lan permission")
	ErrLanInvalidURL        = errors.New("invalid LAN destination url")
	ErrLanAddressRefused    = errors.New("LAN destination address refused")
	ErrLanResolveFailed     = errors.New("LAN destination name does not resolve")
	ErrLanIPChanged         = errors.New("LAN destination address differs from the confirmed one")
	ErrLanCertChanged       = errors.New("LAN destination certificate differs from the confirmed one")
	ErrLanUnreachable       = errors.New("LAN destination unreachable")
	ErrLanInvalidInject     = errors.New("invalid key injection")
	ErrLanInvalidTemplate   = plugin.ErrLanInvalidTemplate
	ErrLanSecretRequired    = errors.New("a key is required for this injection mode")
	ErrLanSecretInvalid     = errors.New("invalid key")
	ErrLanInvalidLabel      = plugin.ErrLanInvalidLabel
	ErrLanLabelTaken        = plugin.ErrLanLabelTaken
	ErrLanInvalidServerKind = plugin.ErrLanInvalidServerKind
	// ErrLanSourceNotFound: the plugin has no source of that id.
	ErrLanSourceNotFound = errors.New("no such LAN source")
	// ErrLanSourceRequired: a revoke names no source.
	ErrLanSourceRequired = errors.New("a LAN source id is required")
	// ErrLanTooManySources: the plugin holds MaxLanSources already.
	ErrLanTooManySources = errors.New("too many LAN sources for this plugin")
	// ErrLanNotGranted, ErrLanSourceAmbiguous and ErrLanAddressChanged are
	// the FetchLan refusals.
	ErrLanNotGranted      = plugin.ErrLanNotGranted
	ErrLanSourceAmbiguous = plugin.ErrLanSourceAmbiguous
	ErrLanAddressChanged  = plugin.ErrLanAddressChanged
)

const (
	lanProbeTimeout   = 5 * time.Second
	lanResolveTimeout = landest.LookupTimeout
	// lanResolveCacheTTL is how long FetchLan reuses a name's answers.
	lanResolveCacheTTL = 30 * time.Second
	maxLanSecretLen    = 4096
	// MaxLanSources bounds the sources of one plugin: a household's servers,
	// not a fleet.
	MaxLanSources = 16
)

// Names a key may never be injected under: the request's framing, its host,
// and the forwarding headers the broker drops.
var lanReservedHeaderNames = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true, "connection": true,
	"te": true, "trailer": true, "upgrade": true, "keep-alive": true, "proxy-connection": true,
	"proxy-authorization": true, "forwarded": true, "via": true, "x-real-ip": true,
	"cookie": true,
}

// lanQueryKeyRe keeps a query key to characters no encoding changes.
var lanQueryKeyRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,64}$`)

// LanProbeTarget is one connection the prober makes.
type LanProbeTarget struct {
	Scheme string
	Host   string
	IP     net.IP
	Port   int
}

// LanProber connects to a target and, over HTTPS, returns the leaf
// certificate. Over HTTP it returns nil and only proves the port answers.
type LanProber func(ctx context.Context, t LanProbeTarget) (*x509.Certificate, error)

// LanResolver resolves a host name.
type LanResolver func(ctx context.Context, host string) ([]net.IP, error)

// LanAutoRevokeHook is told when a grant disappears without an admin asking
// for it (permission set changed at an update), for the audit.
type LanAutoRevokeHook func(ctx context.Context, revoked *plugin.LanDestination, reason string)

// LanSourceForgetter is told a source is gone, so what is kept of it in
// memory goes too (*historyimport.Service drops its preview). The stored
// mapping and report go with the row (foreign key cascade).
type LanSourceForgetter interface {
	ForgetSource(pluginID, sourceID string)
}

// lanPluginReader is what the service reads of a plugin.
type lanPluginReader interface {
	GetByID(ctx context.Context, id string) (*plugin.Plugin, error)
}

// LanDestinationService owns the grant of a plugin's LAN destination: only
// Set writes it, Get reads it without the key, Probe shows what Set would
// store, and ResolveForFetch hands the broker a destination it may dial.
type LanDestinationService struct {
	plugins    lanPluginReader
	repo       plugin.LanDestinationRepository
	resolve    LanResolver
	reverse    LanReverseResolver
	probe      LanProber
	dockerDNS  func() bool
	ownIPs     ssrf.InterfaceAddrsFunc
	now        func() time.Time
	autoRevoke LanAutoRevokeHook
	forget     LanSourceForgetter
	// box keeps the key encrypted at rest; nil stores it as given (tests).
	box shared.SecretBox

	cacheMu sync.Mutex
	cache   map[string]lanCacheEntry
}

type lanCacheEntry struct {
	ips []net.IP
	at  time.Time
}

// LanOption configures a LanDestinationService.
type LanOption func(*LanDestinationService)

// LanWithResolver replaces the system resolver.
func LanWithResolver(r LanResolver) LanOption {
	return func(s *LanDestinationService) { s.resolve = r }
}

// LanReverseResolver returns the names an address answers to.
type LanReverseResolver func(ctx context.Context, addr string) ([]string, error)

// LanWithReverseResolver replaces the reverse lookup at Docker's embedded DNS.
func LanWithReverseResolver(r LanReverseResolver) LanOption {
	return func(s *LanDestinationService) { s.reverse = r }
}

// LanWithProber replaces the network prober.
func LanWithProber(p LanProber) LanOption {
	return func(s *LanDestinationService) { s.probe = p }
}

// LanWithDockerDNS replaces the detection of Docker's embedded DNS.
func LanWithDockerDNS(f func() bool) LanOption {
	return func(s *LanDestinationService) { s.dockerDNS = f }
}

// LanWithInterfaceAddrs replaces the host's interface address source.
func LanWithInterfaceAddrs(f ssrf.InterfaceAddrsFunc) LanOption {
	return func(s *LanDestinationService) { s.ownIPs = f }
}

// LanWithClock replaces time.Now.
func LanWithClock(now func() time.Time) LanOption {
	return func(s *LanDestinationService) { s.now = now }
}

// LanWithSecretBox stores the key encrypted and opens it only for FetchLan.
func LanWithSecretBox(box shared.SecretBox) LanOption {
	return func(s *LanDestinationService) { s.box = box }
}

// LanWithSourceForgetter wires what forgets a revoked source in memory.
func LanWithSourceForgetter(f LanSourceForgetter) LanOption {
	return func(s *LanDestinationService) { s.forget = f }
}

// SetSourceForgetter wires the forgetter after construction. Wire-time only.
func (s *LanDestinationService) SetSourceForgetter(f LanSourceForgetter) { s.forget = f }

// LanWithAutoRevokeHook wires the audit of a grant dropped by an update.
func LanWithAutoRevokeHook(h LanAutoRevokeHook) LanOption {
	return func(s *LanDestinationService) { s.autoRevoke = h }
}

func NewLanDestinationService(plugins lanPluginReader, repo plugin.LanDestinationRepository, opts ...LanOption) *LanDestinationService {
	s := &LanDestinationService{
		plugins:   plugins,
		repo:      repo,
		resolve:   landest.SystemResolve,
		reverse:   landest.DockerReverse,
		dockerDNS: landest.ResolvConfIsDockerEmbedded,
		now:       time.Now,
		cache:     map[string]lanCacheEntry{},
	}
	for _, o := range opts {
		o(s)
	}
	if s.probe == nil {
		s.probe = s.networkProbe
	}
	return s
}

// networkProbe connects through the LAN dialer, so the always-refused classes
// hold on the probe too, and reads the leaf certificate over HTTPS.
func (s *LanDestinationService) networkProbe(ctx context.Context, t LanProbeTarget) (*x509.Certificate, error) {
	d := ssrf.NewLanDialer(landest.Refused.Hold(ssrf.LanOptions{IP: t.IP, Port: t.Port, InterfaceAddrs: s.ownIPs}))
	return landest.Probe(ctx, d, landest.ProbeTarget{Scheme: t.Scheme, Host: t.Host, IP: t.IP, Port: t.Port}, t.Scheme == "https", lanProbeTimeout)
}

// ParsedLanURL is a destination as the administrator typed it.
type ParsedLanURL struct {
	Scheme string
	Host   string
	Port   int
	// BasePath is the path the tool answers under ("/radarr"); empty for
	// the root.
	BasePath string
}

// maxLanURLBytes bounds the address the administrator types.
const maxLanURLBytes = 2048

// ParseLanURL accepts scheme://host[:port] followed by an optional base
// path, the path the tool answers under (http://192.168.1.20:8264/radarr):
// no credentials, query or fragment, and a base path held to the checks a
// plugin's path passes (plugin.NormalizeLanBasePath).
func ParseLanURL(raw string) (ParsedLanURL, error) {
	u, err := landest.ParseURL(raw, landest.Rules{NumericLastLabel: true, Path: true, MaxLen: maxLanURLBytes})
	if err != nil {
		return ParsedLanURL{}, ErrLanInvalidURL
	}
	base, err := plugin.NormalizeLanBasePath(u.Path)
	if err != nil {
		return ParsedLanURL{}, ErrLanInvalidURL
	}
	return ParsedLanURL{Scheme: u.Scheme, Host: u.Host, Port: u.Port, BasePath: base}, nil
}

// inspector is the shared destination reader, on this service's resolvers,
// with the refusals the automations hold too.
func (s *LanDestinationService) inspector() landest.Inspector {
	return landest.Inspector{
		Resolve:   landest.Resolver(s.resolve),
		Reverse:   landest.ReverseResolver(s.reverse),
		DockerDNS: s.dockerDNS,
		OwnIPs:    s.ownIPs,
		Refuse:    landest.Refused,
	}
}

// lanError maps a refusal of the shared reader to this service's own.
func lanError(err error) error {
	switch {
	case errors.Is(err, landest.ErrInvalidURL):
		return ErrLanInvalidURL
	case errors.Is(err, landest.ErrResolveFailed):
		return ErrLanResolveFailed
	case errors.Is(err, landest.ErrAddressRefused):
		return ErrLanAddressRefused
	}
	return err
}

// containerAddress returns, among the answers for host, the address of the
// container Docker itself names host on one of the server's own networks;
// nil when there is none (landest.Inspector.Container).
func (s *LanDestinationService) containerAddress(ctx context.Context, host string, answers []net.IP) net.IP {
	if s.reverse == nil {
		return nil
	}
	return s.inspector().Container(ctx, host, answers)
}

// pickAddress resolves host and returns the address to pin: the first answer
// (IPv4 first) outside the always-refused classes.
func (s *LanDestinationService) pickAddress(ctx context.Context, host string) (net.IP, []net.IP, error) {
	ip, answers, err := s.inspector().Pick(ctx, host)
	if err != nil {
		return nil, answers, lanError(err)
	}
	return ip, answers, nil
}

func (s *LanDestinationService) requireLanPlugin(ctx context.Context, pluginID string) (*plugin.Plugin, error) {
	p, err := s.plugins.GetByID(ctx, pluginID)
	if err != nil || p == nil {
		return nil, ErrPluginNotFound
	}
	if !slices.Contains(p.Permissions, plugin.PermissionNetworkLAN) {
		return p, ErrLanPermissionMissing
	}
	return p, nil
}

// LanView is a grant as the admin page reads it.
type LanView struct {
	PermissionDeclared bool
	// Destination is the source. Its Secret is the caller's to withhold: the
	// admin RPC only reports whether one is set.
	Destination    *plugin.LanDestination
	AddressChanged bool
	CurrentIP      string
	// SecretNeedsReentry: a key is stored but cannot be decrypted.
	SecretNeedsReentry bool
}

// LanList is every source of a plugin as the admin page reads them.
type LanList struct {
	PermissionDeclared bool
	Sources            []*LanView
}

// openSecret returns the clear key of a grant; ok is false when it is stored
// encrypted and cannot be decrypted.
func (s *LanDestinationService) openSecret(d *plugin.LanDestination) (string, bool) {
	if s.box == nil {
		return d.Secret, true
	}
	return s.box.Open(secretbox.PluginLanAAD(d.PluginID, d.SourceID), d.Secret)
}

// List reads every source of a plugin, each checked live like Get.
func (s *LanDestinationService) List(ctx context.Context, pluginID string) (*LanList, error) {
	ctx, span := tracing.StartSpan(ctx, "app.plugin.lan.List")
	defer span.End()
	_, err := s.requireLanPlugin(ctx, pluginID)
	if errors.Is(err, ErrPluginNotFound) {
		return nil, err
	}
	out := &LanList{PermissionDeclared: err == nil, Sources: []*LanView{}}
	all, err := s.repo.List(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	for _, d := range all {
		v := s.view(ctx, d)
		v.PermissionDeclared = out.PermissionDeclared
		out.Sources = append(out.Sources, v)
	}
	return out, nil
}

// Get reads one source of a plugin and checks, live, that its name still
// resolves to the pinned address.
func (s *LanDestinationService) Get(ctx context.Context, pluginID, sourceID string) (*LanView, error) {
	ctx, span := tracing.StartSpan(ctx, "app.plugin.lan.Get")
	defer span.End()
	_, err := s.requireLanPlugin(ctx, pluginID)
	if errors.Is(err, ErrPluginNotFound) {
		return nil, err
	}
	declared := err == nil
	if strings.TrimSpace(sourceID) == "" {
		return nil, ErrLanSourceRequired
	}
	d, err := s.repo.Get(ctx, pluginID, sourceID)
	if errors.Is(err, shared.ErrNotFound) {
		return nil, ErrLanSourceNotFound
	}
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, d)
	v.PermissionDeclared = declared
	return v, nil
}

func (s *LanDestinationService) view(ctx context.Context, d *plugin.LanDestination) *LanView {
	view := &LanView{Destination: d}
	if _, ok := s.openSecret(d); !ok {
		view.SecretNeedsReentry = true
	}
	if d.DynamicDNS {
		// A name stored as a container that Docker no longer names so must be
		// confirmed again: it is then pinned like any other name.
		ips, rerr := s.resolveFresh(ctx, d.Host)
		if rerr != nil || s.containerAddress(ctx, d.Host, ips) == nil {
			view.AddressChanged = true
			if ip, _, perr := s.pickAddress(ctx, d.Host); perr == nil {
				view.CurrentIP = ip.String()
			}
		}
	}
	if needsPinCheck(d) {
		ips, rerr := s.resolveFresh(ctx, d.Host)
		if rerr != nil || !containsIP(ips, net.ParseIP(d.PinnedIP)) {
			view.AddressChanged = true
			if rerr == nil {
				if ip, _, perr := s.pickAddress(ctx, d.Host); perr == nil {
					view.CurrentIP = ip.String()
				} else if len(ips) > 0 {
					view.CurrentIP = ips[0].String()
				}
			}
		}
	}
	return view
}

func needsPinCheck(d *plugin.LanDestination) bool {
	return !d.DynamicDNS && net.ParseIP(d.Host) == nil
}

func containsIP(ips []net.IP, want net.IP) bool {
	if want == nil {
		return false
	}
	for _, ip := range ips {
		if ip.Equal(want) {
			return true
		}
	}
	return false
}

func (s *LanDestinationService) resolveFresh(ctx context.Context, host string) ([]net.IP, error) {
	rctx, cancel := context.WithTimeout(ctx, lanResolveTimeout)
	defer cancel()
	ips, err := s.resolve(rctx, host)
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	s.cache[host] = lanCacheEntry{ips: ips, at: s.now()}
	s.cacheMu.Unlock()
	return ips, nil
}

func (s *LanDestinationService) resolveCached(ctx context.Context, host string) ([]net.IP, error) {
	s.cacheMu.Lock()
	e, ok := s.cache[host]
	s.cacheMu.Unlock()
	if ok && s.now().Sub(e.at) < lanResolveCacheTTL {
		return e.ips, nil
	}
	return s.resolveFresh(ctx, host)
}

// LanProbeResult is what Probe found; nothing of it is stored.
type LanProbeResult struct {
	ParsedLanURL
	ResolvedIP   string
	Dynamic      bool
	PlainHTTP    bool
	Reachable    bool
	CertSHA256   string
	CertSubject  string
	CertNotAfter time.Time
	Error        string
}

// Probe resolves what the admin typed, connects, and over HTTPS reads the
// certificate, so both can be confirmed before Set.
func (s *LanDestinationService) Probe(ctx context.Context, pluginID, rawURL string) (*LanProbeResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.plugin.lan.Probe")
	defer span.End()
	if _, err := s.requireLanPlugin(ctx, pluginID); err != nil {
		return nil, err
	}
	u, err := ParseLanURL(rawURL)
	if err != nil {
		return nil, err
	}
	ip, answers, err := s.pickAddress(ctx, u.Host)
	if err != nil {
		return nil, err
	}
	container := s.containerAddress(ctx, u.Host, answers)
	if container != nil {
		ip = container
	}
	res := &LanProbeResult{
		ParsedLanURL: u,
		ResolvedIP:   ip.String(),
		Dynamic:      container != nil,
		PlainHTTP:    u.Scheme == "http",
	}
	cert, perr := s.probe(ctx, LanProbeTarget{Scheme: u.Scheme, Host: u.Host, IP: ip, Port: u.Port})
	if perr != nil {
		res.Error = perr.Error()
		return res, nil
	}
	res.Reachable = true
	if cert != nil {
		res.CertSHA256 = ssrf.SPKISHA256(cert)
		res.CertSubject = cert.Subject.String()
		res.CertNotAfter = cert.NotAfter
	}
	return res, nil
}

// LanSetInput is one SetPluginLanDestination call.
type LanSetInput struct {
	PluginID string
	// SourceID is the source changed or revoked; empty adds a new source.
	SourceID string
	// Label names the source; required on a new one, kept when empty on a
	// change. ServerKind "" lets the plugin detect the server.
	Label               string
	ServerKind          string
	Revoke              bool
	URL                 string
	InjectMode          string
	InjectName          string
	InjectTemplate      string
	Secret              string
	ConfirmedIP         string
	ConfirmedCertSHA256 string
	ActorID             string
}

// Actions of a Set, for the audit.
const (
	LanActionGrant  = "grant"
	LanActionChange = "change"
	LanActionRevoke = "revoke"
)

// LanSetResult is what Set did. Action is empty for a revoke of nothing.
type LanSetResult struct {
	Action   string
	Previous *plugin.LanDestination
	Current  *plugin.LanDestination
}

// Set adds (SourceID empty), changes or revokes one of a plugin's LAN
// sources.
func (s *LanDestinationService) Set(ctx context.Context, in LanSetInput) (*LanSetResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.plugin.lan.Set")
	defer span.End()
	in.SourceID = strings.TrimSpace(in.SourceID)

	var prev *plugin.LanDestination
	if in.SourceID != "" {
		d, err := s.repo.Get(ctx, in.PluginID, in.SourceID)
		switch {
		case errors.Is(err, shared.ErrNotFound):
		case err != nil:
			return nil, err
		default:
			prev = d
		}
	}

	if in.Revoke {
		if _, getErr := s.plugins.GetByID(ctx, in.PluginID); getErr != nil {
			return nil, ErrPluginNotFound
		}
		if in.SourceID == "" {
			return nil, ErrLanSourceRequired
		}
		removed, delErr := s.repo.Delete(ctx, in.PluginID, in.SourceID)
		if delErr != nil {
			return nil, delErr
		}
		res := &LanSetResult{Previous: prev}
		if removed {
			res.Action = LanActionRevoke
			s.forgetSource(in.PluginID, in.SourceID)
		}
		return res, nil
	}

	if _, plugErr := s.requireLanPlugin(ctx, in.PluginID); plugErr != nil {
		return nil, plugErr
	}
	if in.SourceID != "" && prev == nil {
		return nil, ErrLanSourceNotFound
	}
	label, kind, err := s.checkLabelAndKind(ctx, in, prev)
	if err != nil {
		return nil, err
	}
	u, err := ParseLanURL(in.URL)
	if err != nil {
		return nil, err
	}
	mode, name, err := normalizeInject(in.InjectMode, in.InjectName)
	if err != nil {
		return nil, err
	}
	template := plugin.LanInjectKeyPlaceholder
	if mode != plugin.LanInjectNone {
		if template, err = plugin.NormalizeLanInjectTemplate(in.InjectTemplate); err != nil {
			return nil, err
		}
	}

	ip, answers, err := s.pickAddress(ctx, u.Host)
	if err != nil {
		return nil, err
	}
	container := s.containerAddress(ctx, u.Host, answers)
	dynamic := container != nil
	if dynamic {
		ip = container
	}
	sourceID := in.SourceID
	if prev == nil {
		sourceID = id.New(plugin.LanSourceIDPrefix)
	}
	next := &plugin.LanDestination{
		PluginID:   in.PluginID,
		SourceID:   sourceID,
		Label:      label,
		ServerKind: kind,
		Scheme:     u.Scheme,
		Host:       u.Host,
		Port:       u.Port,
		BasePath:   u.BasePath,
		DynamicDNS: dynamic,
		InjectMode: mode,
		InjectName: name,
		GrantedBy:  in.ActorID,
		GrantedAt:  s.now().UTC(),
		// The template is no secret: the key is substituted at each request.
		InjectTemplate: template,
	}
	if !dynamic {
		confirmed := net.ParseIP(strings.TrimSpace(in.ConfirmedIP))
		if confirmed == nil || !confirmed.Equal(ip) {
			return nil, ErrLanIPChanged
		}
		next.PinnedIP = ip.String()
	}

	if u.Scheme == "https" {
		cert, perr := s.probe(ctx, LanProbeTarget{Scheme: u.Scheme, Host: u.Host, IP: ip, Port: u.Port})
		if perr != nil || cert == nil {
			return nil, ErrLanUnreachable
		}
		got := ssrf.SPKISHA256(cert)
		if !strings.EqualFold(got, strings.TrimSpace(in.ConfirmedCertSHA256)) {
			return nil, ErrLanCertChanged
		}
		next.CertSHA256 = got
	}

	if mode != plugin.LanInjectNone {
		secret := in.Secret
		kept := false
		if secret == "" && prev != nil && sameEndpoint(prev, next) {
			// A stored key that cannot be decrypted is no key to keep.
			if _, ok := s.openSecret(prev); ok {
				secret, kept = prev.Secret, true
			}
		}
		if secret == "" {
			return nil, ErrLanSecretRequired
		}
		if !kept && (len(secret) > maxLanSecretLen || strings.IndexFunc(secret, isControlRune) >= 0 || secretbox.IsSealed(secret)) {
			return nil, ErrLanSecretInvalid
		}
		if !kept && s.box != nil {
			sealed, serr := s.box.Seal(secretbox.PluginLanAAD(in.PluginID, sourceID), secret)
			if serr != nil {
				return nil, serr
			}
			secret = sealed
		}
		next.Secret = secret
	}

	if err := s.repo.Upsert(ctx, next); err != nil {
		return nil, err
	}
	res := &LanSetResult{Action: LanActionGrant, Previous: prev, Current: next}
	if prev != nil {
		res.Action = LanActionChange
	}
	return res, nil
}

// checkLabelAndKind normalizes the label (required on a new source, kept
// when empty on a change) and the server kind, refuses a label another
// source of the plugin holds whatever the case, and bounds the sources.
func (s *LanDestinationService) checkLabelAndKind(ctx context.Context, in LanSetInput, prev *plugin.LanDestination) (string, string, error) {
	raw := in.Label
	if strings.TrimSpace(raw) == "" && prev != nil {
		raw = prev.Label
	}
	label, err := plugin.NormalizeLanLabel(raw)
	if err != nil {
		return "", "", err
	}
	kind, err := plugin.NormalizeLanServerKind(in.ServerKind)
	if err != nil {
		return "", "", err
	}
	all, err := s.repo.List(ctx, in.PluginID)
	if err != nil {
		return "", "", err
	}
	if prev == nil && len(all) >= MaxLanSources {
		return "", "", ErrLanTooManySources
	}
	for _, d := range all {
		if (prev == nil || d.SourceID != prev.SourceID) && strings.EqualFold(d.Label, label) {
			return "", "", ErrLanLabelTaken
		}
	}
	return label, kind, nil
}

func (s *LanDestinationService) forgetSource(pluginID, sourceID string) {
	if s.forget != nil {
		s.forget.ForgetSource(pluginID, sourceID)
	}
}

func isControlRune(r rune) bool { return r < 0x20 || r == 0x7f }

// sameEndpoint: a stored key may only follow the very server it was typed for.
func sameEndpoint(a, b *plugin.LanDestination) bool {
	return a.Scheme == b.Scheme && a.Host == b.Host && a.Port == b.Port && a.BasePath == b.BasePath &&
		a.PinnedIP == b.PinnedIP && a.DynamicDNS == b.DynamicDNS
}

func normalizeInject(mode, name string) (string, string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	name = strings.TrimSpace(name)
	switch mode {
	case "", plugin.LanInjectNone:
		return plugin.LanInjectNone, "", nil
	case plugin.LanInjectHeader:
		if !plugin.LanInjectNameRe.MatchString(name) {
			return "", "", ErrLanInvalidInject
		}
		lower := strings.ToLower(name)
		if lanReservedHeaderNames[lower] || strings.HasPrefix(lower, "x-forwarded-") {
			return "", "", ErrLanInvalidInject
		}
		return mode, name, nil
	case plugin.LanInjectQuery:
		if !lanQueryKeyRe.MatchString(name) {
			return "", "", ErrLanInvalidInject
		}
		return mode, name, nil
	}
	return "", "", ErrLanInvalidInject
}

// ResolveForFetch returns the source the broker may dial for pluginID:
// sourceID names it; empty picks the plugin's only source. ErrLanNotGranted
// without such a source, ErrLanSourceAmbiguous for an empty sourceID among
// several, ErrLanAddressChanged when a pinned name no longer resolves to the
// confirmed address, or a container name is no longer a container Docker
// names so. For a container name, the copy returned carries in PinnedIP the
// address recognized for this request, the only one the broker dials.
func (s *LanDestinationService) ResolveForFetch(ctx context.Context, pluginID, sourceID string) (*plugin.LanDestination, error) {
	d, err := s.pickSource(ctx, pluginID, strings.TrimSpace(sourceID))
	if err != nil {
		return nil, err
	}
	if !d.DynamicDNS && net.ParseIP(d.PinnedIP) == nil {
		return nil, ErrLanAddressChanged
	}
	if needsPinCheck(d) {
		ips, rerr := s.resolveCached(ctx, d.Host)
		if rerr != nil || !containsIP(ips, net.ParseIP(d.PinnedIP)) {
			return nil, ErrLanAddressChanged
		}
	}
	// The key is decrypted here, for this one request, on a copy: the stored
	// grant keeps it encrypted. One that cannot be decrypted is not injected.
	out := *d
	if d.DynamicDNS {
		ips, rerr := s.resolveFresh(ctx, d.Host)
		if rerr != nil {
			return nil, ErrLanAddressChanged
		}
		container := s.containerAddress(ctx, d.Host, ips)
		if container == nil {
			return nil, ErrLanAddressChanged
		}
		out.PinnedIP = container.String()
	}
	plain, ok := s.openSecret(d)
	if !ok {
		slog.WarnContext(ctx, "plugin LAN destination key cannot be decrypted, the administrator must type it again",
			slog.String("plugin", pluginID), slog.String("source", d.SourceID))
	}
	out.Secret = plain
	return &out, nil
}

func (s *LanDestinationService) pickSource(ctx context.Context, pluginID, sourceID string) (*plugin.LanDestination, error) {
	if sourceID != "" {
		d, err := s.repo.Get(ctx, pluginID, sourceID)
		if errors.Is(err, shared.ErrNotFound) {
			return nil, ErrLanNotGranted
		}
		return d, err
	}
	all, err := s.repo.List(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	switch len(all) {
	case 0:
		return nil, ErrLanNotGranted
	case 1:
		return all[0], nil
	}
	return nil, ErrLanSourceAmbiguous
}

// RevokeOnPermissionChange drops every source of the plugin when an update
// changes its permission set: the admin granted them to the code they saw,
// with the permissions it asked for then.
func (s *LanDestinationService) RevokeOnPermissionChange(ctx context.Context, pluginID string, oldPerms, newPerms []string, reason string) (bool, error) {
	if DiffPermissions(oldPerms, newPerms).IsEmpty() {
		return false, nil
	}
	all, err := s.repo.List(ctx, pluginID)
	if err != nil {
		return false, err
	}
	revoked := false
	for _, prev := range all {
		removed, err := s.repo.Delete(ctx, pluginID, prev.SourceID)
		if err != nil {
			return revoked, err
		}
		if !removed {
			continue
		}
		revoked = true
		s.forgetSource(pluginID, prev.SourceID)
		slog.InfoContext(ctx, "plugin LAN destination revoked by an update", slog.String("plugin", pluginID),
			slog.String("source", prev.SourceID), slog.String("reason", reason))
		if s.autoRevoke != nil {
			s.autoRevoke(ctx, prev, reason)
		}
	}
	return revoked, nil
}

// LanAuditDetails is what an audit entry records of a grant: never the key.
func LanAuditDetails(d *plugin.LanDestination) map[string]any {
	if d == nil {
		return map[string]any{}
	}
	return map[string]any{
		"source_id":       d.SourceID,
		"label":           d.Label,
		"server_kind":     d.ServerKind,
		"scheme":          d.Scheme,
		"host":            d.Host,
		"port":            d.Port,
		"ip":              d.PinnedIP,
		"dynamic_dns":     d.DynamicDNS,
		"inject_mode":     d.InjectMode,
		"inject_name":     d.InjectName,
		"inject_template": d.InjectTemplate,
	}
}
