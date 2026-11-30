// Package landest reads a destination an administrator typed for one of
// their own servers: it parses and checks the URL, resolves the name, picks
// the address to pin outside the classes no destination may be, and
// recognizes the name of a container of the server's own Docker networks.
// The plugins' LAN sources and the automations both go through it; what
// differs between them is a parameter (Rules, Refusals), never a copy.
package landest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

// LookupTimeout bounds one forward or reverse lookup.
const LookupTimeout = 5 * time.Second

// Refusals of a destination; each caller maps them to its own translated
// error.
var (
	ErrInvalidURL     = errors.New("landest: invalid destination url")
	ErrResolveFailed  = errors.New("landest: destination name does not resolve")
	ErrAddressRefused = errors.New("landest: destination address refused")
)

// URL is a destination as typed: its origin and, when Rules.Path allows it,
// the raw path and query that follow.
type URL struct {
	Scheme string
	Host   string
	Port   int
	// Path is "/" or, with Rules.Path, the raw path and query as typed.
	Path string
}

// Rules are what a caller accepts beyond scheme://host[:port].
type Rules struct {
	// Path lets a path and a query follow the origin; the caller checks
	// their content. Without it only a trailing "/" may follow, and no
	// credentials, query or fragment.
	Path bool
	// NumericLastLabel accepts a name whose last label is all digits or
	// starts with "0x", which some resolvers read as an address
	// ("2130706433", "0x7f.1").
	NumericLastLabel bool
	// MaxLen bounds the whole URL; 0 for no bound.
	MaxLen int
}

// ParseURL accepts http(s)://host[:port] and what r lets follow it. The host
// is an address or a lower-case DNS name; never credentials.
func ParseURL(raw string, r Rules) (URL, error) {
	raw = strings.TrimSpace(raw)
	refusedChars := "\\ \t\r\n"
	if r.Path {
		refusedChars += "#"
	}
	if raw == "" || strings.ContainsAny(raw, refusedChars) || (r.MaxLen > 0 && len(raw) > r.MaxLen) {
		return URL{}, ErrInvalidURL
	}
	var u *url.URL
	path := "/"
	if r.Path {
		scheme, rest, ok := strings.Cut(raw, "://")
		if !ok {
			return URL{}, ErrInvalidURL
		}
		authority := rest
		if i := strings.IndexAny(rest, "/?"); i >= 0 {
			authority, path = rest[:i], rest[i:]
			if path[0] == '?' {
				path = "/" + path
			}
		}
		if strings.ContainsAny(authority, "{@") {
			return URL{}, ErrInvalidURL
		}
		parsed, err := url.Parse(scheme + "://" + authority)
		if err != nil || parsed.User != nil || parsed.Opaque != "" || parsed.Path != "" || parsed.RawQuery != "" {
			return URL{}, ErrInvalidURL
		}
		u = parsed
	} else {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
			return URL{}, ErrInvalidURL
		}
		if parsed.Path != "" && parsed.Path != "/" {
			return URL{}, ErrInvalidURL
		}
		u = parsed
	}
	out := URL{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Hostname()), Path: path}
	if out.Scheme != "http" && out.Scheme != "https" {
		return URL{}, ErrInvalidURL
	}
	if out.Host == "" || strings.Contains(out.Host, "%") || strings.HasSuffix(out.Host, ".") {
		return URL{}, ErrInvalidURL
	}
	if net.ParseIP(out.Host) == nil && !ValidName(out.Host, r.NumericLastLabel) {
		return URL{}, ErrInvalidURL
	}
	out.Port = 80
	if out.Scheme == "https" {
		out.Port = 443
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return URL{}, ErrInvalidURL
		}
		out.Port = n
	} else if strings.HasSuffix(u.Host, ":") {
		return URL{}, ErrInvalidURL
	}
	return out, nil
}

// ValidName accepts a lower-case DNS name; numericLastLabel also accepts a
// last label of digits only or starting with "0x".
func ValidName(host string, numericLastLabel bool) bool {
	labels := strings.Split(host, ".")
	if !numericLastLabel {
		last := labels[len(labels)-1]
		if strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") {
			return false
		}
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

// Resolver resolves a host name.
type Resolver func(ctx context.Context, host string) ([]net.IP, error)

// ReverseResolver returns the names an address answers to.
type ReverseResolver func(ctx context.Context, addr string) ([]string, error)

// SystemResolve resolves through the system resolver.
func SystemResolve(ctx context.Context, host string) ([]net.IP, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.IP)
	}
	return out, nil
}

// Refusals are what a caller refuses on top of the classes no destination
// may be (ssrf.CheckLanAddress: loopback, link-local, unspecified,
// multicast, broadcast, the server's own addresses).
type Refusals struct {
	// Hosts are names refused before any lookup.
	Hosts []string
	// IPs are addresses never picked, recognized or dialed.
	IPs []net.IP
	// NetworkEdges refuses the network and broadcast address of the
	// server's own networks.
	NetworkEdges bool
}

// Refused is what a destination on the local network may never be, for the
// plugins and the automations alike: the cloud metadata services, never a
// tool of the administrator whatever network they sit on, and the network
// and broadcast addresses of the server's own networks.
var Refused = Refusals{
	Hosts:        []string{"metadata.google.internal", "metadata", "instance-data"},
	IPs:          []net.IP{net.ParseIP("100.100.100.200"), net.ParseIP("fd00:ec2::254")},
	NetworkEdges: true,
}

// Hold returns o refusing these addresses at the connection too.
func (r Refusals) Hold(o ssrf.LanOptions) ssrf.LanOptions {
	o.Refused = slices.Clone(r.IPs)
	o.RefuseNetworkEdges = r.NetworkEdges
	return o
}

// RefusedIP reports an address of r.IPs.
func (r Refusals) RefusedIP(ip net.IP) bool {
	for _, b := range r.IPs {
		if ip != nil && b.Equal(ip) {
			return true
		}
	}
	return false
}

// Inspector resolves and recognizes destinations. Every field but Resolve
// may be nil: no reverse lookup or no Docker DNS means no container.
type Inspector struct {
	Resolve   Resolver
	Reverse   ReverseResolver
	DockerDNS func() bool
	// OwnIPs lists the server's interface addresses; nil means the system's.
	OwnIPs ssrf.InterfaceAddrsFunc
	Refuse Refusals
}

// Lookup returns host as an address, or its answers.
func (in Inspector) Lookup(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	rctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	answers, err := in.Resolve(rctx, host)
	if err != nil || len(answers) == 0 {
		return nil, ErrResolveFailed
	}
	return answers, nil
}

// Pick resolves host and returns the address to pin: the first answer, IPv4
// first, outside every refused class. The answers are returned too, for
// Container.
func (in Inspector) Pick(ctx context.Context, host string) (net.IP, []net.IP, error) {
	if slices.Contains(in.Refuse.Hosts, host) {
		return nil, nil, ErrAddressRefused
	}
	ips, err := in.Lookup(ctx, host)
	if err != nil {
		return nil, nil, err
	}
	own, err := ssrf.OwnInterfaceIPs(in.OwnIPs)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: cannot read the host's own addresses", ErrAddressRefused)
	}
	var nets []*net.IPNet
	if in.Refuse.NetworkEdges {
		if nets, err = ssrf.OwnNetworks(in.OwnIPs); err != nil {
			return nil, nil, fmt.Errorf("%w: cannot read the host's own networks", ErrAddressRefused)
		}
	}
	ordered := slices.Clone(ips)
	slices.SortStableFunc(ordered, func(a, b net.IP) int {
		av, bv := a.To4() != nil, b.To4() != nil
		switch {
		case av && !bv:
			return -1
		case bv && !av:
			return 1
		}
		return 0
	})
	for _, ip := range ordered {
		if ssrf.CheckLanAddress(ip, 1, nil, 1, own) != nil || in.Refuse.RefusedIP(ip) || ssrf.NetworkEdge(ip, nets) {
			continue
		}
		return ip, ips, nil
	}
	return nil, ips, ErrAddressRefused
}

// Container returns, among the answers for host, the address of the
// container Docker itself names host, on one of the server's own networks;
// nil when there is none. Docker's embedded DNS forwards to the upstream
// resolver the names it does not know, and the reverse lookups of the
// addresses it does not know, so neither a single-label name nor a reverse
// answer carrying that name proves anything. Docker answers the reverse
// lookup of a container's address itself, as "<container>.<network>": the
// network part is read from the server's own address on that network, and
// the answer for a container must carry the same one.
func (in Inspector) Container(ctx context.Context, host string, answers []net.IP) net.IP {
	host = strings.ToLower(host)
	if net.ParseIP(host) != nil || strings.Contains(host, ".") || in.DockerDNS == nil || !in.DockerDNS() || in.Reverse == nil {
		return nil
	}
	nets, err := ssrf.OwnNetworks(in.OwnIPs)
	if err != nil || len(nets) == 0 {
		return nil
	}
	own, err := ssrf.OwnInterfaceIPs(in.OwnIPs)
	if err != nil {
		return nil
	}
	for _, ip := range answers {
		if !ssrf.InsideHostRange(ip, nets) || ssrf.CheckLanAddress(ip, 1, nil, 1, own) != nil || in.Refuse.RefusedIP(ip) {
			continue
		}
		suffixes := in.networkNames(ctx, ip, nets, own)
		if len(suffixes) == 0 {
			continue
		}
		for _, n := range in.reverseNames(ctx, ip) {
			first, rest, _ := strings.Cut(n, ".")
			if first == host && slices.Contains(suffixes, rest) {
				return ip
			}
		}
	}
	return nil
}

// networkNames returns what follows the container name in Docker's reverse
// answers on the network holding ip, read from the server's own addresses
// on that network.
func (in Inspector) networkNames(ctx context.Context, ip net.IP, nets []*net.IPNet, own []net.IP) []string {
	var out []string
	for _, n := range nets {
		if !n.Contains(ip) {
			continue
		}
		for _, o := range own {
			if !n.Contains(o) {
				continue
			}
			for _, name := range in.reverseNames(ctx, o) {
				if _, rest, ok := strings.Cut(name, "."); ok && rest != "" && !slices.Contains(out, rest) {
					out = append(out, rest)
				}
			}
		}
	}
	return out
}

// reverseNames is the reverse lookup of ip, lower-cased, without the final dot.
func (in Inspector) reverseNames(ctx context.Context, ip net.IP) []string {
	rctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	names, err := in.Reverse(rctx, ip.String())
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, strings.ToLower(strings.TrimSuffix(n, ".")))
	}
	return out
}

// ProbeTarget is one connection a probe makes.
type ProbeTarget struct {
	Scheme string
	Host   string
	IP     net.IP
	Port   int
}

// Probe connects to t.IP:t.Port through d, so the dialer's policy holds on
// the probe too, and with readCert reads the leaf certificate over TLS.
// Nothing is sent over the connection.
func Probe(ctx context.Context, d *net.Dialer, t ProbeTarget, readCert bool, timeout time.Duration) (*x509.Certificate, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d.Timeout = timeout
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(t.IP.String(), strconv.Itoa(t.Port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if !readCert {
		return nil, nil
	}
	serverName := t.Host
	if net.ParseIP(serverName) != nil {
		serverName = ""
	}
	//nolint:gosec // G402: the probe only reads the certificate to show its key to the admin; nothing is sent over it.
	tc := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: serverName, MinVersion: tls.VersionTLS12})
	if dl, ok := ctx.Deadline(); ok {
		if err := tc.SetDeadline(dl); err != nil {
			return nil, err
		}
	}
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, errors.New("server sent no certificate")
	}
	return certs[0], nil
}
