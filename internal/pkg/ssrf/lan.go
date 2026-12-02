package ssrf

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The LAN dialer is the opposite of the safe dialer: it reaches ONE private
// address the administrator granted, and nothing else. A few classes stay out
// of reach whatever was granted, because no media server lives there and the
// server itself does: loopback, link-local, unspecified, multicast,
// broadcast, and the addresses of the container's own interfaces.

// ErrLanRefused is returned when a LAN connection targets an address or a
// port other than the granted one, or an always-refused class.
var ErrLanRefused = errors.New("ssrf: connection refused by the LAN destination policy")

// ErrLanPinMismatch is returned when the server's public key is not the one
// the administrator confirmed, or when no key was confirmed.
var ErrLanPinMismatch = errors.New("ssrf: server certificate does not match the confirmed key")

// InterfaceAddrsFunc lists the host's own interface addresses.
type InterfaceAddrsFunc func() ([]net.Addr, error)

// AlwaysRefusedLan reports whether ip belongs to a class no LAN grant can
// open: loopback, link-local, unspecified, multicast or broadcast.
func AlwaysRefusedLan(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// 0.0.0.0/8 and the limited broadcast address.
		if v4[0] == 0 || v4.Equal(net.IPv4bcast) {
			return true
		}
		return false
	}
	// IPv4-compatible and 6to4 forms can embed a loopback or a link-local v4
	// that To4 does not unwrap.
	return lanV4Compatible.Contains(ip) || lan6to4.Contains(ip)
}

var (
	lanV4Compatible = mustCIDR("::/96")
	lan6to4         = mustCIDR("2002::/16")
)

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// CheckLanAddress is the whole LAN policy as a pure function. ip and port are
// the address a socket is about to connect to; grantedIP is the pinned
// address (nil in dynamic mode, where any address outside the always-refused
// classes is accepted); grantedPort is always enforced; ownIPs are the
// container's own interface addresses.
func CheckLanAddress(ip net.IP, port int, grantedIP net.IP, grantedPort int, ownIPs []net.IP) error {
	if ip == nil || port <= 0 || port != grantedPort {
		return ErrLanRefused
	}
	if AlwaysRefusedLan(ip) {
		return ErrLanRefused
	}
	for _, own := range ownIPs {
		if own != nil && own.Equal(ip) {
			return ErrLanRefused
		}
	}
	if grantedIP != nil && !grantedIP.Equal(ip) {
		return ErrLanRefused
	}
	return nil
}

// OwnInterfaceIPs reads the interface addresses through src (nil means
// net.InterfaceAddrs). An error is returned as is so the caller fails closed.
func OwnInterfaceIPs(src InterfaceAddrsFunc) ([]net.IP, error) {
	if src == nil {
		src = net.InterfaceAddrs
	}
	addrs, err := src()
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		switch v := a.(type) {
		case *net.IPNet:
			out = append(out, v.IP)
		case *net.IPAddr:
			out = append(out, v.IP)
		default:
			if ip := net.ParseIP(strings.Split(a.String(), "/")[0]); ip != nil {
				out = append(out, ip)
			}
		}
	}
	return out, nil
}

// LanOptions describes one granted destination.
type LanOptions struct {
	// IP is the pinned address; nil selects dynamic mode (the name is
	// resolved at each connection and each answer is checked).
	IP net.IP
	// Port is the only port that may be dialed.
	Port int
	// CertSHA256 is the hex SHA-256 of the leaf's SubjectPublicKeyInfo. A TLS
	// connection with an empty pin fails.
	CertSHA256 string
	// Timeout bounds the whole request.
	Timeout time.Duration
	// InterfaceAddrs lists the host's own addresses, read at connect time;
	// nil means net.InterfaceAddrs.
	InterfaceAddrs InterfaceAddrsFunc
	// Within, when set, confines every connection to these networks, never
	// their network or broadcast address. A name resolved at each connection
	// (IP nil) needs it: the resolver that answers may not be the one the
	// administrator trusted.
	Within []*net.IPNet
	// Refused are addresses never dialed whatever the grant (metadata services).
	Refused []net.IP
	// RefuseNetworkEdges never dials the network or broadcast address of the
	// host's own networks, read at connect time.
	RefuseNetworkEdges bool

	// allowLoopback lets this package's own tests reach a local listener.
	allowLoopback bool
}

func (o LanOptions) control(_, address string, _ syscall.RawConn) error {
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return ErrLanRefused
	}
	ip := net.ParseIP(host)
	port, err := strconv.Atoi(portStr)
	if ip == nil || err != nil {
		return ErrLanRefused
	}
	if o.allowLoopback && ip.IsLoopback() && port == o.Port && (o.IP == nil || o.IP.Equal(ip)) {
		return nil
	}
	own, err := OwnInterfaceIPs(o.InterfaceAddrs)
	if err != nil {
		return ErrLanRefused
	}
	if err := CheckLanAddress(ip, port, o.IP, o.Port, own); err != nil {
		return err
	}
	for _, r := range o.Refused {
		if r.Equal(ip) {
			return ErrLanRefused
		}
	}
	if len(o.Within) > 0 && !InsideHostRange(ip, o.Within) {
		return ErrLanRefused
	}
	if o.RefuseNetworkEdges {
		nets, err := OwnNetworks(o.InterfaceAddrs)
		if err != nil || NetworkEdge(ip, nets) {
			return ErrLanRefused
		}
	}
	return nil
}

// NetworkEdge reports the network or broadcast address of one of nets.
func NetworkEdge(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) && !InsideHostRange(ip, []*net.IPNet{n}) {
			return true
		}
	}
	return false
}

// InsideHostRange reports whether ip lies in one of nets and is neither its
// network nor its broadcast address.
func InsideHostRange(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if !n.Contains(ip) {
			continue
		}
		ones, bits := n.Mask.Size()
		if bits-ones < 2 {
			return true
		}
		base := n.IP.Mask(n.Mask)
		bcast := make(net.IP, len(base))
		for i := range base {
			bcast[i] = base[i] | ^n.Mask[i]
		}
		cand := ip
		if v4 := ip.To4(); v4 != nil && len(base) == net.IPv4len {
			cand = v4
		}
		return !cand.Equal(base) && !cand.Equal(bcast)
	}
	return false
}

// OwnNetworks lists the networks of the host's own non-loopback interfaces.
func OwnNetworks(src InterfaceAddrsFunc) ([]*net.IPNet, error) {
	if src == nil {
		src = net.InterfaceAddrs
	}
	addrs, err := src()
	if err != nil {
		return nil, err
	}
	var out []*net.IPNet
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() {
			continue
		}
		ip := n.IP
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		mask := n.Mask
		if len(ip) == net.IPv4len && len(mask) == net.IPv6len {
			mask = mask[12:]
		}
		out = append(out, &net.IPNet{IP: ip.Mask(mask), Mask: mask})
	}
	return out, nil
}

// NewLanDialer returns a dialer whose Control runs the LAN policy on the
// address actually connected, after resolution.
func NewLanDialer(o LanOptions) *net.Dialer {
	return &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   o.control,
	}
}

// SPKISHA256 is the hex SHA-256 of a certificate's SubjectPublicKeyInfo.
func SPKISHA256(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// LanTLSConfig returns the TLS configuration of a pinned LAN destination. LAN
// servers are self-signed or carry a certificate for another name, so the
// chain and the name cannot be verified: the pin IS the verification, checked
// in VerifyConnection, and an empty pin refuses every connection.
func LanTLSConfig(pin string) *tls.Config {
	want := strings.ToLower(strings.TrimSpace(pin))
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		//nolint:gosec // G402: the chain is replaced by the SPKI pin checked in VerifyConnection below; there is no unpinned mode.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			return VerifyLanPin(cs, want)
		},
	}
}

// VerifyLanPin compares the leaf's SPKI hash with pin in constant time.
func VerifyLanPin(cs tls.ConnectionState, pin string) error {
	want := strings.ToLower(strings.TrimSpace(pin))
	if len(want) != sha256.Size*2 || len(cs.PeerCertificates) == 0 {
		return ErrLanPinMismatch
	}
	got := SPKISHA256(cs.PeerCertificates[0])
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return ErrLanPinMismatch
	}
	return nil
}

// NewLanHTTPClient returns a client that reaches the granted destination only.
// In pinned mode every connection goes to IP:Port, whatever the URL's host
// resolves to, so the name is only used for the Host header and SNI. Proxy is
// nil and no redirect is followed.
func NewLanHTTPClient(o LanOptions) *http.Client {
	dialer := NewLanDialer(o)
	pinned := o.IP
	port := o.Port
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, p, err := net.SplitHostPort(addr)
			if err != nil || p != strconv.Itoa(port) {
				return nil, ErrLanRefused
			}
			if pinned != nil {
				addr = net.JoinHostPort(pinned.String(), p)
			}
			return dialer.DialContext(ctx, network, addr)
		},
		TLSClientConfig:        LanTLSConfig(o.CertSHA256),
		TLSHandshakeTimeout:    10 * time.Second,
		ExpectContinueTimeout:  time.Second,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   o.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
