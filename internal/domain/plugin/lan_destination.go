package plugin

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PermissionNetworkLAN lets a plugin reach the one server of the
// administrator's network the administrator granted to it (FetchLan).
const PermissionNetworkLAN = "network.lan"

// How the administrator's key travels to the LAN destination.
const (
	LanInjectNone   = "none"
	LanInjectHeader = "header"
	LanInjectQuery  = "query"
)

// LanDestination is a plugin's grant: the one server of the administrator's
// network it may reach. Written by the administrator alone; the plugin never
// reads it, and Secret never leaves the core.
type LanDestination struct {
	PluginID string
	Scheme   string // "http" or "https"
	Host     string // as the administrator typed it
	Port     int
	// PinnedIP is the address confirmed at the grant; empty when DynamicDNS.
	PinnedIP string
	// DynamicDNS marks a name Docker's embedded DNS answers: resolved at each
	// connection, the port and the always-refused classes still apply.
	DynamicDNS bool
	CertSHA256 string // https: hex SHA-256 of the leaf's SubjectPublicKeyInfo
	InjectMode string // LanInjectNone, LanInjectHeader or LanInjectQuery
	InjectName string
	// InjectTemplate is the value sent, with LanInjectKeyPlaceholder standing
	// for the key; empty means the bare key.
	InjectTemplate string
	Secret         string
	GrantedBy      string // user id; empty when that user is gone
	GrantedAt      time.Time
}

// Origin is scheme://host:port, the only base a FetchLan URL is built on.
func (d *LanDestination) Origin() string {
	return d.Scheme + "://" + net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
}

// LanInjectKeyPlaceholder marks where the key goes in an inject template.
const LanInjectKeyPlaceholder = "{key}"

// MaxLanInjectTemplateLen bounds an inject template, in bytes.
const MaxLanInjectTemplateLen = 256

// ErrLanInvalidTemplate: the template does not hold the placeholder exactly
// once, is too long, or carries a non-printable character.
var ErrLanInvalidTemplate = errors.New("invalid key injection template")

// NormalizeLanInjectTemplate trims the template, defaults it to the bare key
// and checks it: LanInjectKeyPlaceholder exactly once, at most
// MaxLanInjectTemplateLen bytes, printable ASCII only (no CR, LF or other
// control character, which could split a header).
func NormalizeLanInjectTemplate(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" {
		return LanInjectKeyPlaceholder, nil
	}
	if len(t) > MaxLanInjectTemplateLen || strings.Count(t, LanInjectKeyPlaceholder) != 1 {
		return "", ErrLanInvalidTemplate
	}
	for i := range len(t) {
		if t[i] < 0x20 || t[i] > 0x7e {
			return "", ErrLanInvalidTemplate
		}
	}
	return t, nil
}

// InjectValue is what travels to the destination: the template with the key
// in place of LanInjectKeyPlaceholder.
func (d *LanDestination) InjectValue(secret string) string {
	t := d.InjectTemplate
	if t == "" {
		t = LanInjectKeyPlaceholder
	}
	return strings.Replace(t, LanInjectKeyPlaceholder, secret, 1)
}

// LanInjectNameRe is the grammar of a header name carrying the key: an HTTP
// token.
var LanInjectNameRe = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")

// The broker's refusals: no grant, or a pinned name that no longer resolves
// to the confirmed address.
var (
	ErrLanNotGranted     = errors.New("no LAN destination granted")
	ErrLanAddressChanged = errors.New("LAN destination address changed")
)

// LanDestinationRepository stores the grants (plugin_lan_destinations).
type LanDestinationRepository interface {
	// Get returns shared.ErrNotFound when the plugin has no grant.
	Get(ctx context.Context, pluginID string) (*LanDestination, error)
	Upsert(ctx context.Context, d *LanDestination) error
	// Delete reports whether a row was removed.
	Delete(ctx context.Context, pluginID string) (bool, error)
}
