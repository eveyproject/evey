package plugin

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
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
	Secret     string
	GrantedBy  string // user id; empty when that user is gone
	GrantedAt  time.Time
}

// Origin is scheme://host:port, the only base a FetchLan URL is built on.
func (d *LanDestination) Origin() string {
	return d.Scheme + "://" + net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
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
