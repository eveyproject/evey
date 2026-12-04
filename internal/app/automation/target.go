package automation

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/pkg/landest"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

const (
	probeTimeout = 5 * time.Second
	maxPathBytes = 2048
)

// Refusals of a destination; none carries a secret.
var (
	ErrInvalidURL     = errors.New("invalid automation url")
	ErrAddressRefused = errors.New("automation address refused")
	ErrResolveFailed  = errors.New("automation host does not resolve")
	ErrIPChanged      = errors.New("automation address differs from the confirmed one")
	ErrCertChanged    = errors.New("automation certificate differs from the confirmed one")
	ErrUnreachable    = errors.New("automation destination unreachable")
	ErrAddressMoved   = errors.New("the destination's name no longer resolves to the confirmed address")
)

// urlRules: an automation's URL carries a path and a query, and a name that
// a resolver could read as an address is refused.
var urlRules = landest.Rules{Path: true, MaxLen: maxPathBytes}

// Target is a destination as the administrator typed it: the origin and the
// path template.
type Target struct {
	Scheme string
	Host   string
	Port   int
	Path   string
}

// Origin is scheme://host:port.
func (t Target) Origin() string {
	return t.Scheme + "://" + net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
}

// ParseTarget accepts scheme://host[:port][/path][?query], variables allowed
// in the path and the query only: no credentials, no fragment, nothing that
// could name another server once filled in.
func ParseTarget(raw string) (Target, error) {
	u, err := landest.ParseURL(raw, urlRules)
	if err != nil {
		return Target{}, ErrInvalidURL
	}
	t := Target{Scheme: u.Scheme, Host: u.Host, Port: u.Port, Path: u.Path}
	if err := checkPath(t.Path); err != nil {
		return Target{}, err
	}
	if err := automation.CheckTemplate(t.Path); err != nil {
		return Target{}, err
	}
	return t, nil
}

// checkPath refuses a path that could name another server or leave the one
// it names: a "//" prefix, a control character, a backslash, or a "." or ".."
// segment (a requester's title filled in as one would climb out of the path
// the administrator wrote).
func checkPath(p string) error {
	if p == "" || p[0] != '/' || strings.HasPrefix(p, "//") || len(p) > maxPathBytes {
		return ErrInvalidURL
	}
	path, _, _ := strings.Cut(p, "?")
	for seg := range strings.SplitSeq(path, "/") {
		if seg == "." || seg == ".." {
			return ErrInvalidURL
		}
	}
	for _, r := range p {
		if r <= 0x20 || r == 0x7f || r == '\\' || r == '#' {
			return ErrInvalidURL
		}
	}
	return nil
}

// Resolver resolves a host name.
type Resolver func(ctx context.Context, host string) ([]net.IP, error)

// Prober connects to ip:port and, over HTTPS, returns the leaf certificate.
type Prober func(ctx context.Context, t Target, ip net.IP, network string) (*x509.Certificate, error)

// inspector is the shared destination reader with the automations' refusals.
func (s *Service) inspector() landest.Inspector {
	return landest.Inspector{
		Resolve:   landest.Resolver(s.resolve),
		Reverse:   landest.ReverseResolver(s.reverse),
		DockerDNS: s.dockerDNS,
		OwnIPs:    s.ownIPs,
		Refuse:    landest.Refused,
	}
}

// Placement is where a destination lives, as the save confirms it.
type Placement struct {
	Network string
	IP      net.IP
	Dynamic bool
}

// place resolves host and decides its network: the first answer (IPv4 first)
// outside the refused classes; a private or reserved one makes it a LAN
// destination, pinned unless it is a container Docker itself names so.
func (s *Service) place(ctx context.Context, host string) (Placement, error) {
	in := s.inspector()
	ip, answers, err := in.Pick(ctx, host)
	switch {
	case errors.Is(err, landest.ErrResolveFailed):
		return Placement{}, ErrResolveFailed
	case err != nil:
		return Placement{}, ErrAddressRefused
	}
	if c := in.Container(ctx, host, answers); c != nil {
		return Placement{Network: automation.NetworkLAN, IP: c, Dynamic: true}, nil
	}
	if !ssrf.IsPrivateOrReserved(ip) {
		return Placement{Network: automation.NetworkPublic, IP: ip}, nil
	}
	return Placement{Network: automation.NetworkLAN, IP: ip}, nil
}

// networkProbe connects through the dialer the sends use, so the refusals
// hold on the probe too, and reads the leaf certificate over HTTPS on the
// local network.
func (s *Service) networkProbe(ctx context.Context, t Target, ip net.IP, network string) (*x509.Certificate, error) {
	var d *net.Dialer
	if network == automation.NetworkLAN {
		d = ssrf.NewLanDialer(landest.Refused.Hold(ssrf.LanOptions{IP: ip, Port: t.Port, InterfaceAddrs: s.ownIPs}))
	} else {
		d = ssrf.NewSafeDialer()
	}
	pt := landest.ProbeTarget{Scheme: t.Scheme, Host: t.Host, IP: ip, Port: t.Port}
	return landest.Probe(ctx, d, pt, t.Scheme == "https" && network == automation.NetworkLAN, probeTimeout)
}

// ProbeResult is what Probe found; nothing of it is stored.
type ProbeResult struct {
	Target
	Network      string
	ResolvedIP   string
	Dynamic      bool
	PlainHTTP    bool
	Reachable    bool
	CertSHA256   string
	CertSubject  string
	CertNotAfter time.Time
	Error        string
}

// Probe resolves what the admin typed and connects, so the address (and, on
// the local network over HTTPS, the certificate) can be confirmed at the save.
func (s *Service) Probe(ctx context.Context, rawURL string) (*ProbeResult, error) {
	if s.demo {
		return nil, ErrDemo
	}
	t, err := ParseTarget(rawURL)
	if err != nil {
		return nil, err
	}
	p, err := s.place(ctx, t.Host)
	if err != nil {
		return nil, err
	}
	res := &ProbeResult{
		Target:     t,
		Network:    p.Network,
		ResolvedIP: p.IP.String(),
		Dynamic:    p.Dynamic,
		PlainHTTP:  t.Scheme == "http",
	}
	cert, perr := s.probe(ctx, t, p.IP, p.Network)
	if perr != nil {
		res.Error = perr.Error()
		return res, nil //nolint:nilerr // an unreachable address is the probe's answer, shown to the administrator
	}
	res.Reachable = true
	if cert != nil {
		res.CertSHA256 = ssrf.SPKISHA256(cert)
		res.CertSubject = cert.Subject.String()
		res.CertNotAfter = cert.NotAfter
	}
	return res, nil
}
