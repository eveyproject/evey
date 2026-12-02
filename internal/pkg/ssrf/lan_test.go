package ssrf

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func mustIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	if ip == nil {
		t.Fatalf("bad ip %q", s)
	}
	return ip
}

func TestCheckLanAddress_Refusals(t *testing.T) {
	granted := net.ParseIP("192.168.1.20")
	own := []net.IP{net.ParseIP("172.18.0.5"), net.ParseIP("fd00::5")}
	cases := []struct {
		name    string
		ip      string
		port    int
		granted net.IP
	}{
		{"loopback", "127.0.0.1", 8096, nil},
		{"loopback v6", "::1", 8096, nil},
		{"loopback granted", "127.0.0.1", 8096, net.ParseIP("127.0.0.1")},
		{"link-local", "169.254.169.254", 8096, nil},
		{"link-local granted", "169.254.1.1", 8096, net.ParseIP("169.254.1.1")},
		{"link-local v6", "fe80::1", 8096, nil},
		{"unspecified", "0.0.0.0", 8096, nil},
		{"unspecified v6", "::", 8096, nil},
		{"this network", "0.1.2.3", 8096, nil},
		{"multicast", "224.0.0.251", 8096, nil},
		{"multicast v6", "ff02::fb", 8096, nil},
		{"broadcast", "255.255.255.255", 8096, nil},
		{"mapped loopback", "::ffff:127.0.0.1", 8096, nil},
		{"v4-compatible loopback", "::7f00:1", 8096, nil},
		{"6to4 loopback", "2002:7f00:1::", 8096, nil},
		{"own interface ip", "172.18.0.5", 8096, nil},
		{"own interface ip granted", "172.18.0.5", 8096, net.ParseIP("172.18.0.5")},
		{"own interface ip v6", "fd00::5", 8096, nil},
		{"another private ip", "192.168.1.21", 8096, granted},
		{"another port", "192.168.1.20", 22, granted},
		{"port zero", "192.168.1.20", 0, granted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckLanAddress(mustIP(t, tc.ip), tc.port, tc.granted, 8096, own)
			if !errors.Is(err, ErrLanRefused) {
				t.Fatalf("CheckLanAddress(%s:%d) = %v, want ErrLanRefused", tc.ip, tc.port, err)
			}
		})
	}
	if err := CheckLanAddress(nil, 8096, nil, 8096, own); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("nil ip: %v", err)
	}
}

func TestCheckLanAddress_Accepts(t *testing.T) {
	own := []net.IP{net.ParseIP("172.17.0.3")}
	// The Docker gateway is the host as the container sees it: refused by the
	// safe dialer, accepted here when it is the granted destination.
	if err := CheckLanAddress(mustIP(t, "172.17.0.1"), 8096, mustIP(t, "172.17.0.1"), 8096, own); err != nil {
		t.Fatalf("granted gateway refused: %v", err)
	}
	if err := CheckLanAddress(mustIP(t, "::ffff:192.168.1.20"), 32400, mustIP(t, "192.168.1.20"), 32400, own); err != nil {
		t.Fatalf("mapped form of the granted ip refused: %v", err)
	}
	// Dynamic mode: any address outside the refused classes, on the port.
	if err := CheckLanAddress(mustIP(t, "172.20.0.7"), 8096, nil, 8096, own); err != nil {
		t.Fatalf("dynamic mode refused a container address: %v", err)
	}
	if err := CheckLanAddress(mustIP(t, "172.20.0.7"), 8097, nil, 8096, own); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("dynamic mode accepted another port: %v", err)
	}
}

func TestLanControl_ReadsInterfacesAndFailsClosed(t *testing.T) {
	o := LanOptions{IP: mustIP(t, "10.0.0.9"), Port: 80, InterfaceAddrs: func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.9"), Mask: net.CIDRMask(24, 32)}}, nil
	}}
	if err := o.control("tcp", "10.0.0.9:80", nil); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("own interface address accepted: %v", err)
	}
	o.InterfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("boom") }
	if err := o.control("tcp", "10.0.0.9:80", nil); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("interface read error did not fail closed: %v", err)
	}
	o.InterfaceAddrs = func() ([]net.Addr, error) { return nil, nil }
	if err := o.control("tcp", "10.0.0.9:80", nil); err != nil {
		t.Fatalf("granted address refused: %v", err)
	}
	for _, bad := range []string{"not-an-ip:80", "10.0.0.9", "10.0.0.9:x"} {
		if err := o.control("tcp", bad, nil); !errors.Is(err, ErrLanRefused) {
			t.Fatalf("control(%q) = %v, want refused", bad, err)
		}
	}
}

// In production loopback is always refused, so the real dialer never reaches
// a local listener.
func TestLanHTTPClient_RefusesLoopbackInProduction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	c := NewLanHTTPClient(LanOptions{IP: net.ParseIP("127.0.0.1"), Port: port, Timeout: 2 * time.Second})
	_, err := c.Get(srv.URL)
	if !errors.Is(err, ErrLanRefused) {
		t.Fatalf("want ErrLanRefused, got %v", err)
	}
}

func lanTestOptions(t *testing.T, rawURL string) LanOptions {
	t.Helper()
	u, _ := url.Parse(rawURL)
	port, _ := strconv.Atoi(u.Port())
	return LanOptions{
		IP:             net.ParseIP("127.0.0.1"),
		Port:           port,
		Timeout:        5 * time.Second,
		InterfaceAddrs: func() ([]net.Addr, error) { return nil, nil },
		allowLoopback:  true,
	}
}

// The pinned IP is dialed whatever the URL's host says: a name that would
// resolve elsewhere still lands on the granted address.
func TestLanHTTPClient_DialsPinnedIPAndKeepsHost(t *testing.T) {
	var gotHost string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	o := lanTestOptions(t, srv.URL)
	c := NewLanHTTPClient(o)
	resp, err := c.Get("http://media.invalid:" + strconv.Itoa(o.Port) + "/x")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()
	if gotHost != "media.invalid:"+strconv.Itoa(o.Port) {
		t.Fatalf("host header = %q", gotHost)
	}
	// Another port in the URL is refused before any dial.
	if _, err := c.Get("http://media.invalid:1/x"); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("another port: %v", err)
	}
}

func TestLanHTTPClient_RedirectNotFollowedAndNoProxy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()
	c := NewLanHTTPClient(lanTestOptions(t, srv.URL))
	if tr := c.Transport.(*http.Transport); tr.Proxy != nil {
		t.Fatal("LAN client must not use a proxy")
	}
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want the 302 itself", resp.StatusCode)
	}
}

func TestLanHTTPClient_TLSPin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secure")
	}))
	defer srv.Close()
	pin := SPKISHA256(srv.Certificate())

	o := lanTestOptions(t, srv.URL)
	o.CertSHA256 = pin
	resp, err := NewLanHTTPClient(o).Get(srv.URL)
	if err != nil {
		t.Fatalf("right pin refused: %v", err)
	}
	resp.Body.Close()

	o.CertSHA256 = "00" + pin[2:]
	if _, err := NewLanHTTPClient(o).Get(srv.URL); !errors.Is(err, ErrLanPinMismatch) {
		t.Fatalf("wrong pin: %v", err)
	}
	o.CertSHA256 = ""
	if _, err := NewLanHTTPClient(o).Get(srv.URL); !errors.Is(err, ErrLanPinMismatch) {
		t.Fatalf("empty pin must fail closed: %v", err)
	}
}

func TestVerifyLanPin_NoCertificate(t *testing.T) {
	if err := VerifyLanPin(tls.ConnectionState{}, "ab"); !errors.Is(err, ErrLanPinMismatch) {
		t.Fatalf("got %v", err)
	}
}

func TestLanDialer_DynamicModeChecksEachAnswer(t *testing.T) {
	o := LanOptions{Port: 9, InterfaceAddrs: func() ([]net.Addr, error) { return nil, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := NewLanDialer(o).DialContext(ctx, "tcp", "localhost:9")
	if !errors.Is(err, ErrLanRefused) {
		t.Fatalf("dynamic name resolving to loopback: %v", err)
	}
}

func TestLanControl_WithinAndRefused(t *testing.T) {
	own := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("172.28.10.10"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	nets, err := OwnNetworks(own)
	if err != nil || len(nets) != 1 {
		t.Fatalf("nets %v err %v", nets, err)
	}
	o := LanOptions{Port: 80, InterfaceAddrs: own, Within: nets, Refused: []net.IP{net.ParseIP("172.28.10.99")}}
	cases := map[string]bool{
		"172.28.10.31:80":  true,
		"172.28.10.31:81":  false, // port
		"172.28.11.31:80":  false, // outside the networks
		"1.1.1.1:80":       false,
		"172.28.10.255:80": false, // broadcast
		"172.28.10.0:80":   false, // network
		"172.28.10.99:80":  false, // refused
		"172.28.10.10:80":  false, // own address
	}
	for addr, ok := range cases {
		err := o.control("tcp", addr, nil)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want allowed=%v", addr, err, ok)
		}
	}
}

// The network and broadcast address of the host's own networks are refused
// at the connection, a pinned address included, when the grant asks it.
func TestLanControl_RefuseNetworkEdges(t *testing.T) {
	own := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.7.10"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	for addr, ok := range map[string]bool{
		"192.168.7.31:80":  true,
		"192.168.7.0:80":   false,
		"192.168.7.255:80": false,
		"10.1.2.3:80":      true,
	} {
		host, _, _ := net.SplitHostPort(addr)
		o := LanOptions{IP: mustIP(t, host), Port: 80, InterfaceAddrs: own, RefuseNetworkEdges: true}
		if err := o.control("tcp", addr, nil); (err == nil) != ok {
			t.Errorf("%s: err = %v, want allowed=%v", addr, err, ok)
		}
		o.RefuseNetworkEdges = false
		if err := o.control("tcp", addr, nil); err != nil {
			t.Errorf("%s without the option: %v", addr, err)
		}
	}
	o := LanOptions{IP: mustIP(t, "192.168.7.31"), Port: 80, RefuseNetworkEdges: true, InterfaceAddrs: func() ([]net.Addr, error) {
		return nil, errors.New("boom")
	}}
	if err := o.control("tcp", "192.168.7.31:80", nil); !errors.Is(err, ErrLanRefused) {
		t.Fatalf("an unreadable interface list did not fail closed: %v", err)
	}
}
