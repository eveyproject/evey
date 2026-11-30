package landest

import (
	"context"
	"errors"
	"maps"
	"net"
	"testing"
)

func TestReverseName(t *testing.T) {
	for in, want := range map[string]string{
		"172.17.0.7": "7.0.17.172.in-addr.arpa.",
		"fd00::1a":   "a.1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa.",
	} {
		if got, err := ReverseName(in); err != nil || got != want {
			t.Fatalf("%s: %q %v", in, got, err)
		}
	}
	if _, err := ReverseName("jellyfin"); err == nil {
		t.Fatal("a name was accepted")
	}
}

func TestParseURL_OriginOnly(t *testing.T) {
	ok := map[string]URL{
		"http://media.lan:8096":   {Scheme: "http", Host: "media.lan", Port: 8096, Path: "/"},
		"HTTPS://Media.LAN/":      {Scheme: "https", Host: "media.lan", Port: 443, Path: "/"},
		"http://[fd00::1]:8080":   {Scheme: "http", Host: "fd00::1", Port: 8080, Path: "/"},
		"http://2130706433:8096":  {Scheme: "http", Host: "2130706433", Port: 8096, Path: "/"},
		" http://192.168.1.2:80 ": {Scheme: "http", Host: "192.168.1.2", Port: 80, Path: "/"},
	}
	for in, want := range ok {
		got, err := ParseURL(in, Rules{NumericLastLabel: true})
		if err != nil || got != want {
			t.Fatalf("%q: %+v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ftp://h", "http://a@h", "http://h/x", "http://h?q", "http://h?", "http://h#f",
		"http://h:0", "http://h:", "http://h.", "http://h_x", "http://[fe80::1%25eth0]", "http://h x"} {
		if _, err := ParseURL(in, Rules{NumericLastLabel: true}); !errors.Is(err, ErrInvalidURL) {
			t.Fatalf("%q accepted: %v", in, err)
		}
	}
}

func TestParseURL_WithPath(t *testing.T) {
	r := Rules{Path: true, MaxLen: 2048}
	got, err := ParseURL("http://radarr:7878/api/v3/movie?x={{tmdb_id}}", r)
	if err != nil || got.Host != "radarr" || got.Port != 7878 || got.Path != "/api/v3/movie?x={{tmdb_id}}" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := ParseURL("http://h?a=1", r); err != nil || got.Path != "/?a=1" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, in := range []string{"http://2130706433/", "http://0x7f.1/", "http://{{title}}.lan/", "http://u:p@h/",
		"http://h/#frag", "http:h/x"} {
		if _, err := ParseURL(in, r); !errors.Is(err, ErrInvalidURL) {
			t.Fatalf("%q accepted: %v", in, err)
		}
	}
}

func fixture(answers map[string][]net.IP, reverse map[string][]string, docker bool) Inspector {
	return Inspector{
		Resolve: func(_ context.Context, host string) ([]net.IP, error) {
			if ips, ok := answers[host]; ok {
				return ips, nil
			}
			return nil, errors.New("no such host")
		},
		Reverse: func(_ context.Context, addr string) ([]string, error) {
			if names, ok := reverse[addr]; ok {
				return names, nil
			}
			return nil, errors.New("no such host")
		},
		DockerDNS: func() bool { return docker },
		OwnIPs: func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("172.18.0.3"), Mask: net.CIDRMask(16, 32)}}, nil
		},
	}
}

func TestPick_RefusedClassesAndOrder(t *testing.T) {
	in := fixture(map[string][]net.IP{
		"both": {net.ParseIP("fd00::5"), net.ParseIP("192.168.1.5")},
		"self": {net.ParseIP("172.18.0.3")},
		"meta": {net.ParseIP("100.100.100.200"), net.ParseIP("192.168.1.6")},
	}, nil, false)
	if ip, _, err := in.Pick(context.Background(), "both"); err != nil || ip.String() != "192.168.1.5" {
		t.Fatalf("IPv4 first: %v %v", ip, err)
	}
	for _, h := range []string{"127.0.0.1", "169.254.169.254", "0.0.0.0", "self", "::1"} {
		if _, _, err := in.Pick(context.Background(), h); !errors.Is(err, ErrAddressRefused) {
			t.Fatalf("%s: %v", h, err)
		}
	}
	if _, _, err := in.Pick(context.Background(), "nowhere"); !errors.Is(err, ErrResolveFailed) {
		t.Fatalf("unresolved: %v", err)
	}
	// Without refusals, the network edges and the metadata address stay usable
	// (the plugins' rules); with them, they are refused.
	if ip, _, err := in.Pick(context.Background(), "172.18.255.255"); err != nil || ip == nil {
		t.Fatalf("edge without refusal: %v", err)
	}
	in.Refuse = Refusals{Hosts: []string{"metadata"}, IPs: []net.IP{net.ParseIP("100.100.100.200")}, NetworkEdges: true}
	for _, h := range []string{"172.18.255.255", "172.18.0.0", "metadata", "100.100.100.200"} {
		if _, _, err := in.Pick(context.Background(), h); !errors.Is(err, ErrAddressRefused) {
			t.Fatalf("%s: %v", h, err)
		}
	}
	if ip, _, err := in.Pick(context.Background(), "meta"); err != nil || ip.String() != "192.168.1.6" {
		t.Fatalf("refused answer skipped: %v %v", ip, err)
	}
}

// The Docker gateway is the host the server runs on: a tool published on the
// host, or running in the host's network, is reached there, so it stays a
// destination like any other address of the server's networks.
func TestPick_DockerGatewayIsADestination(t *testing.T) {
	in := fixture(nil, nil, true)
	in.Refuse = Refusals{NetworkEdges: true}
	ip, _, err := in.Pick(context.Background(), "172.18.0.1")
	if err != nil || ip.String() != "172.18.0.1" {
		t.Fatalf("gateway refused: %v %v", ip, err)
	}
}

func TestContainer_RecognizedOnlyByDockerItself(t *testing.T) {
	own := map[string][]string{"172.18.0.3": {"evey.media_default."}}
	with := func(extra map[string][]string) map[string][]string {
		m := map[string][]string{}
		maps.Copy(m, own)
		maps.Copy(m, extra)
		return m
	}
	answers := []net.IP{net.ParseIP("172.18.0.7")}
	in := fixture(nil, with(map[string][]string{"172.18.0.7": {"Radarr.media_default."}}), true)
	if ip := in.Container(context.Background(), "radarr", answers); ip == nil || ip.String() != "172.18.0.7" {
		t.Fatalf("container not recognized: %v", ip)
	}
	for _, upstream := range [][]string{{"radarr."}, {"radarr.lan."}, {"radarr.other_default."}, {"other.media_default."}} {
		up := fixture(nil, with(map[string][]string{"172.18.0.7": upstream}), true)
		if ip := up.Container(context.Background(), "radarr", answers); ip != nil {
			t.Fatalf("%v recognized", upstream)
		}
	}
	// A dotted name, Docker's DNS absent, an address outside the server's
	// networks or a refused one is never a container.
	in = fixture(nil, with(map[string][]string{"172.18.0.7": {"radarr.media_default."}, "192.168.1.7": {"radarr.media_default."}}), true)
	if in.Container(context.Background(), "radarr.lan", answers) != nil {
		t.Fatal("dotted name")
	}
	if in.Container(context.Background(), "radarr", []net.IP{net.ParseIP("192.168.1.7")}) != nil {
		t.Fatal("outside the server's networks")
	}
	in.Refuse.IPs = []net.IP{net.ParseIP("172.18.0.7")}
	if in.Container(context.Background(), "radarr", answers) != nil {
		t.Fatal("refused address")
	}
	in.Refuse.IPs = nil
	in.DockerDNS = func() bool { return false }
	if in.Container(context.Background(), "radarr", answers) != nil {
		t.Fatal("without Docker's DNS")
	}
	in = fixture(nil, map[string][]string{"172.18.0.7": {"radarr.media_default."}}, true)
	if in.Container(context.Background(), "radarr", answers) != nil {
		t.Fatal("without the server's own reverse name")
	}
}
