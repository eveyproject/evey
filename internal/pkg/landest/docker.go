package landest

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DockerEmbeddedDNS is the resolver Docker gives the containers of a
// user-defined network.
const DockerEmbeddedDNS = "127.0.0.11"

// ResolvConfIsDockerEmbedded reports whether the container resolves through
// Docker's embedded DNS, which answers the names of the other containers.
func ResolvConfIsDockerEmbedded() bool {
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" && fields[1] == DockerEmbeddedDNS {
			return true
		}
	}
	return false
}

// DockerReverse asks Docker's embedded DNS for the names of addr. The system
// lookup is not used: it reads /etc/hosts first, where Docker writes the
// container's own address under its hostname, without the network.
func DockerReverse(ctx context.Context, addr string) ([]string, error) {
	arpa, err := ReverseName(addr)
	if err != nil {
		return nil, err
	}
	name, err := dnsmessage.NewName(arpa)
	if err != nil {
		return nil, err
	}
	var idb [2]byte
	if _, err = rand.Read(idb[:]); err != nil {
		return nil, err
	}
	id := binary.BigEndian.Uint16(idb[:])
	q := dnsmessage.Message{
		ID:               id,
		RecursionDesired: true,
		Questions:        []dnsmessage.Question{{Name: name, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}},
	}
	packed, err := q.Pack()
	if err != nil {
		return nil, err
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", net.JoinHostPort(DockerEmbeddedDNS, "53"))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(LookupTimeout)
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if _, err = conn.Write(packed); err != nil {
		return nil, err
	}
	buf := make([]byte, 1500)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	var resp dnsmessage.Message
	if err = resp.Unpack(buf[:n]); err != nil {
		return nil, err
	}
	if resp.ID != id || !resp.Response || resp.Truncated || resp.RCode != dnsmessage.RCodeSuccess {
		return nil, errors.New("no usable reverse answer")
	}
	var out []string
	for _, a := range resp.Answers {
		if p, ok := a.Body.(*dnsmessage.PTRResource); ok {
			out = append(out, p.PTR.String())
		}
	}
	return out, nil
}

// ReverseName is the in-addr.arpa or ip6.arpa name of addr.
func ReverseName(addr string) (string, error) {
	ip := net.ParseIP(addr)
	if ip == nil {
		return "", fmt.Errorf("not an address: %q", addr)
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa.", v4[3], v4[2], v4[1], v4[0]), nil
	}
	const hex = "0123456789abcdef"
	var b strings.Builder
	for _, o := range slices.Backward(ip) {
		b.WriteByte(hex[o&0xf])
		b.WriteByte('.')
		b.WriteByte(hex[o>>4])
		b.WriteByte('.')
	}
	b.WriteString("ip6.arpa.")
	return b.String(), nil
}
