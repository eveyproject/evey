package plugin

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PermissionNetworkLAN lets a plugin reach the servers of the administrator's
// network the administrator granted to it (FetchLan).
const PermissionNetworkLAN = "network.lan"

// How the administrator's key travels to the LAN destination.
const (
	LanInjectNone   = "none"
	LanInjectHeader = "header"
	LanInjectQuery  = "query"
)

// LanDestination is one of a plugin's grants, a "source": a server of the
// administrator's network it may reach. A plugin holds zero or more. Written
// by the administrator alone; the plugin never reads it, and Secret never
// leaves the core.
type LanDestination struct {
	PluginID string
	// SourceID names the grant among the plugin's sources ("src-" + hex).
	SourceID string
	// Label is the administrator's name for it, unique per plugin whatever
	// the case.
	Label string
	// ServerKind tells the plugin what the server is ("jellyfin", "plex");
	// empty lets the plugin find out.
	ServerKind string
	Scheme     string // "http" or "https"
	Host       string // as the administrator typed it
	Port       int
	// BasePath is the path the tool answers under on its host ("/radarr"),
	// as the administrator typed it after the port; empty for the root. The
	// host puts it before every path a plugin asks for, and the plugin never
	// sees it (NormalizeLanBasePath).
	BasePath string
	// PinnedIP is the address confirmed at the grant; stored empty when
	// DynamicDNS, and filled for one request with the address recognized then.
	PinnedIP string
	// DynamicDNS marks the name of a container of the server's own Docker
	// networks, recognized by Docker's reverse lookup: resolved and recognized
	// again at each request, since a container's address moves.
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

// LanSourceIDPrefix starts every generated source id.
const LanSourceIDPrefix = "src-"

// Bounds of a source's label and server kind.
const (
	MaxLanLabelLen      = 80
	MaxLanServerKindLen = 32
)

// lanServerKindRe is the grammar of a server kind: a lower-case word the
// plugin dispatches on.
var lanServerKindRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// Refusals of a source's label and server kind.
var (
	ErrLanInvalidLabel      = errors.New("invalid LAN source label")
	ErrLanLabelTaken        = errors.New("another source of this plugin has this label")
	ErrLanInvalidServerKind = errors.New("invalid LAN source server kind")
)

// NormalizeLanLabel trims a label and checks it: 1 to MaxLanLabelLen
// characters, no control character.
func NormalizeLanLabel(l string) (string, error) {
	l = strings.TrimSpace(l)
	if l == "" || utf8.RuneCountInString(l) > MaxLanLabelLen || !utf8.ValidString(l) {
		return "", ErrLanInvalidLabel
	}
	for _, r := range l {
		if unicode.IsControl(r) {
			return "", ErrLanInvalidLabel
		}
	}
	return l, nil
}

// NormalizeLanServerKind trims and lower-cases a server kind; empty stays
// empty (the plugin detects the server).
func NormalizeLanServerKind(k string) (string, error) {
	k = strings.ToLower(strings.TrimSpace(k))
	if k == "" {
		return "", nil
	}
	if !lanServerKindRe.MatchString(k) {
		return "", ErrLanInvalidServerKind
	}
	return k, nil
}

// The broker's refusals: no grant (or no such source), a source to name
// among several, or a pinned name that no longer resolves to the confirmed
// address.
var (
	ErrLanNotGranted      = errors.New("no LAN destination granted")
	ErrLanSourceAmbiguous = errors.New("several LAN sources are granted: say which one")
	ErrLanAddressChanged  = errors.New("LAN destination address changed")
)

// LanDestinationRepository stores the grants (plugin_lan_destinations), one
// row per (plugin, source).
type LanDestinationRepository interface {
	// List returns the plugin's sources, by label; empty when none.
	List(ctx context.Context, pluginID string) ([]*LanDestination, error)
	// Get returns shared.ErrNotFound when the plugin has no such source.
	Get(ctx context.Context, pluginID, sourceID string) (*LanDestination, error)
	// Upsert writes the source (PluginID, SourceID); ErrLanLabelTaken when
	// another source of the plugin holds the label.
	Upsert(ctx context.Context, d *LanDestination) error
	// Delete reports whether a row was removed. The source's import mapping
	// and report go with it (foreign key cascade).
	Delete(ctx context.Context, pluginID, sourceID string) (bool, error)
}

// LanStoredSecret is one source's stored key as the boot sweep reads it.
type LanStoredSecret struct {
	PluginID string
	SourceID string
	Label    string
	Secret   string
}
