package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/pkg/landest"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// LanDestinationResolver hands FetchLan the source granted to a plugin
// (*appplugin.LanDestinationService): sourceID names it, empty picks the
// plugin's only one. It returns plugindomain.ErrLanNotGranted without such a
// source, plugindomain.ErrLanSourceAmbiguous for an empty sourceID among
// several, and plugindomain.ErrLanAddressChanged when a pinned name no longer
// resolves to the confirmed address.
type LanDestinationResolver interface {
	ResolveForFetch(ctx context.Context, pluginID, sourceID string) (*plugindomain.LanDestination, error)
}

const (
	// maxLanPathBytes caps the path a plugin hands FetchLan.
	maxLanPathBytes = 8 << 10
	// maxLanSourceIDBytes caps the source id a plugin names.
	maxLanSourceIDBytes = 64
	// maxLanBodyBytes caps what a plugin POSTs: a tool's API takes a JSON
	// object, not an upload.
	maxLanBodyBytes = 1 << 20
	// minRedactedBodySecret: a shorter key would match ordinary body bytes.
	minRedactedBodySecret = 8
	lanRedacted           = "[redacted]"
)

// methodOverrideHeaders are the headers some frameworks read as the real
// method of a POST.
var methodOverrideHeaders = []string{"X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override"}

// newLanClient is overridable in tests: loopback, where an httptest server
// listens, is always refused by the LAN dialer.
var newLanClient = ssrf.NewLanHTTPClient

// lanOwnNetworks is overridable in tests.
var lanOwnNetworks = ssrf.OwnNetworks

// validateLanPath accepts "/path?query" and nothing that could name another
// server: no scheme, host, userinfo, "//" prefix, backslash, fragment,
// whitespace or control character.
func validateLanPath(p string) error {
	if p == "" || len(p) > maxLanPathBytes || p[0] != '/' || strings.HasPrefix(p, "//") {
		return errors.New("path must start with a single /")
	}
	for _, r := range p {
		if r <= 0x20 || r == 0x7f || r == '\\' || r == '#' {
			return errors.New("path carries a forbidden character")
		}
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" {
		return errors.New("path must not name a server")
	}
	return nil
}

// FetchLan performs a GET, HEAD or POST toward a server of the administrator's
// network granted to the calling plugin, the source req.source_id names, on a
// route its manifest declares (lan_routes). The plugin gives a path; scheme,
// host and port come from the grant, the dialer reaches the pinned address
// (or, for a Docker container name, each answer checked) and nothing else,
// HTTPS is verified by the confirmed public key, the key is added by the host
// and never shown to the plugin, and a redirect is returned, never followed.
func (h *HostServer) FetchLan(ctx context.Context, req *pluginv1.FetchLanRequest) (*pluginv1.FetchResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "pluginhost.FetchLan")
	defer span.End()

	pluginID := pluginIDFromCtx(ctx)
	if pluginID == "" {
		return nil, status.Error(codes.Unauthenticated, "plugin not authenticated")
	}
	if h.demo {
		return nil, status.Error(codes.PermissionDenied, "the LAN is out of reach on a demo instance")
	}
	if err := validateLanPath(req.GetPath()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	method := strings.ToUpper(strings.TrimSpace(req.GetMethod()))
	if method == "" {
		method = http.MethodGet
	}
	if !slices.Contains(plugindomain.LanRouteMethods, method) {
		return nil, status.Error(codes.InvalidArgument, "only GET, HEAD and POST are allowed")
	}
	if len(req.GetBody()) > 0 && method != http.MethodPost {
		return nil, status.Error(codes.InvalidArgument, "only a POST carries a body")
	}
	if len(req.GetBody()) > maxLanBodyBytes {
		return nil, status.Errorf(codes.InvalidArgument, "body is larger than %d bytes", maxLanBodyBytes)
	}

	p, err := h.plugins.GetByID(ctx, pluginID)
	if err != nil || p == nil {
		return nil, status.Errorf(codes.NotFound, "plugin %s not found", pluginID)
	}
	if !p.Enabled {
		return nil, status.Error(codes.PermissionDenied, "plugin is disabled")
	}
	if !slices.Contains(p.Permissions, plugindomain.PermissionNetworkLAN) {
		return nil, status.Error(codes.PermissionDenied, "plugin does not hold network.lan")
	}
	// The key the host adds opens the whole tool: only the calls the
	// manifest declared, and the administrator saw, go through.
	if !plugindomain.LanRouteAllowed(p.LanRoutes, method, req.GetPath()) {
		return nil, status.Errorf(codes.PermissionDenied, "%s on this path is not among the routes the manifest declares (lan_routes)", method)
	}
	if h.lan == nil {
		return nil, status.Error(codes.FailedPrecondition, "no LAN destination granted")
	}
	if len(req.GetSourceId()) > maxLanSourceIDBytes {
		return nil, status.Error(codes.InvalidArgument, "source_id is too long")
	}
	d, err := h.lan.ResolveForFetch(ctx, pluginID, req.GetSourceId())
	switch {
	case errors.Is(err, plugindomain.ErrLanNotGranted):
		if req.GetSourceId() != "" {
			return nil, status.Error(codes.FailedPrecondition, "no LAN destination granted under this source_id")
		}
		return nil, status.Error(codes.FailedPrecondition, "no LAN destination granted")
	case errors.Is(err, plugindomain.ErrLanSourceAmbiguous):
		return nil, status.Error(codes.FailedPrecondition, "several sources: say which one (source_id, as the history.users and history.export payloads name it)")
	case errors.Is(err, plugindomain.ErrLanAddressChanged):
		return nil, status.Error(codes.FailedPrecondition, "address changed: the administrator must confirm the destination again")
	case err != nil || d == nil:
		return nil, status.Error(codes.Unavailable, "LAN destination unavailable")
	}

	if hdrErr := checkHeaderBytes(req.GetHeaders()); hdrErr != nil {
		return nil, hdrErr
	}

	target, err := buildLanURL(d, req.GetPath())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	release, err := acquireFetchSlot(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	defer release()

	var reqBody io.Reader
	if method == http.MethodPost {
		reqBody = bytes.NewReader(req.GetBody())
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, target.String(), reqBody)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "cannot build request")
	}
	copyPluginHeaders(httpReq.Header, req.GetHeaders(), h.realIPHeader, d.InjectName)
	// A method override would turn a declared POST into an undeclared
	// DELETE on a server that honours one.
	for _, k := range methodOverrideHeaders {
		httpReq.Header.Del(k)
	}
	if d.InjectMode == plugindomain.LanInjectHeader && d.InjectName != "" && d.Secret != "" {
		httpReq.Header.Set(d.InjectName, d.InjectValue(d.Secret))
	}
	secrets := lanSecrets(d)

	opts := landest.Refused.Hold(ssrf.LanOptions{Port: d.Port, CertSHA256: d.CertSHA256, Timeout: fetchTimeout})
	// One address is dialed, whatever the name resolves to at the connection:
	// the confirmed one, or for a container name the one recognized for this
	// request, held to the server's own networks.
	opts.IP = net.ParseIP(d.PinnedIP)
	if opts.IP == nil {
		return nil, status.Error(codes.FailedPrecondition, "address changed: the administrator must confirm the destination again")
	}
	if d.DynamicDNS {
		nets, nerr := lanOwnNetworks(nil)
		if nerr != nil || len(nets) == 0 {
			return nil, status.Error(codes.Unavailable, "LAN destination unavailable")
		}
		opts.Within = nets
	}
	client := *newLanClient(opts)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, lanFetchError(err, secrets)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if err != nil {
		return nil, status.Error(codes.Unavailable, "read body failed")
	}
	for _, sec := range secrets {
		if len(sec) >= minRedactedBodySecret {
			body = redactBytes(body, sec)
		}
	}
	truncated := false
	if len(body) > maxFetchBytes {
		body = body[:maxFetchBytes]
		truncated = true
		if len(d.Secret) >= minRedactedBodySecret {
			body = trimSecretPrefixSuffix(body, d.Secret)
		}
	}

	respHeaders := make(map[string]string, len(resp.Header))
	for k := range resp.Header {
		v := resp.Header.Get(k)
		for _, sec := range secrets {
			v = redactString(v, sec)
		}
		if strings.EqualFold(k, "Location") {
			v = hideBasePath(v, d)
		}
		respHeaders[k] = v
	}
	// Redaction and the cap change the body: the server's length would lie.
	delete(respHeaders, "Content-Length")
	return &pluginv1.FetchResponse{
		StatusCode: int32(resp.StatusCode),
		Headers:    respHeaders,
		Body:       body,
		Truncated:  truncated,
	}, nil
}

// buildLanURL joins the grant's origin and the plugin's path, drops any query
// parameter named like the key, adds the key when it travels in the query,
// and checks the result still points at the grant.
func buildLanURL(d *plugindomain.LanDestination, path string) (*url.URL, error) {
	// The base path the tool answers under goes first; the plugin's path,
	// matched against lan_routes on its own, follows it.
	u, err := url.Parse(d.Origin() + d.BasePath + path)
	if err != nil {
		return nil, errors.New("invalid path")
	}
	if !strings.EqualFold(u.Scheme, d.Scheme) || !strings.EqualFold(u.Hostname(), d.Host) || u.Port() != strconv.Itoa(d.Port) || u.User != nil {
		return nil, errors.New("path must not name a server")
	}
	if d.BasePath != "" && !strings.HasPrefix(u.EscapedPath(), d.BasePath+"/") {
		return nil, errors.New("path must stay under the destination")
	}
	if d.InjectName != "" && u.RawQuery != "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, errors.New("invalid query")
		}
		dropped := false
		for k := range q {
			if strings.EqualFold(k, d.InjectName) {
				delete(q, k)
				dropped = true
			}
		}
		if dropped {
			u.RawQuery = q.Encode()
		}
	}
	if d.InjectMode == plugindomain.LanInjectQuery && d.InjectName != "" && d.Secret != "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, errors.New("invalid query")
		}
		q.Set(d.InjectName, d.InjectValue(d.Secret))
		u.RawQuery = q.Encode()
	}
	return u, nil
}

// hideBasePath removes the destination's base path from a redirect, so the
// plugin reads it in its own terms (the path it would ask for next) and
// never learns the prefix: "/radarr/login" becomes "/login".
func hideBasePath(loc string, d *plugindomain.LanDestination) string {
	if d.BasePath == "" {
		return loc
	}
	u, err := url.Parse(loc)
	if err != nil || (u.Host != "" && !strings.EqualFold(u.Hostname(), d.Host)) {
		return loc
	}
	p := u.EscapedPath()
	switch {
	case p == d.BasePath:
		p = "/"
	case strings.HasPrefix(p, d.BasePath+"/"):
		p = strings.TrimPrefix(p, d.BasePath)
	default:
		return loc
	}
	out := p
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

// lanFetchError maps a client error to a status that never carries the URL
// (Go's url.Error embeds it, query and key included) nor the key itself.
func lanFetchError(err error, secrets []string) error {
	switch {
	case errors.Is(err, ssrf.ErrLanRefused):
		return status.Error(codes.PermissionDenied, "the LAN destination policy refused the address")
	case errors.Is(err, ssrf.ErrLanPinMismatch):
		return status.Error(codes.FailedPrecondition, "the server's certificate does not match the confirmed key")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "fetch timed out")
	}
	cause := err
	if ue, ok := errors.AsType[*url.Error](err); ok {
		cause = ue.Err
	}
	msg := "fetch failed"
	if cause != nil {
		m := cause.Error()
		for _, sec := range secrets {
			m = redactString(m, sec)
		}
		msg += ": " + m
	}
	return status.Error(codes.Unavailable, msg)
}

// lanSecrets lists what never goes back to the plugin, longest first: the
// injected value (the template filled in) and the key alone.
func lanSecrets(d *plugindomain.LanDestination) []string {
	if d.Secret == "" {
		return nil
	}
	if v := d.InjectValue(d.Secret); v != d.Secret {
		return []string{v, d.Secret}
	}
	return []string{d.Secret}
}

// secretForms are the spellings a key can come back in: raw, and encoded
// the way a query or a path carries it.
func secretForms(secret string) []string {
	forms := []string{secret}
	for _, f := range []string{url.QueryEscape(secret), url.PathEscape(secret)} {
		if f != secret && !slices.Contains(forms, f) {
			forms = append(forms, f)
		}
	}
	return forms
}

func redactString(s, secret string) string {
	if secret == "" {
		return s
	}
	for _, f := range secretForms(secret) {
		s = strings.ReplaceAll(s, f, lanRedacted)
	}
	return s
}

func redactBytes(b []byte, secret string) []byte {
	for _, f := range secretForms(secret) {
		if bytes.Contains(b, []byte(f)) {
			b = bytes.ReplaceAll(b, []byte(f), []byte(lanRedacted))
		}
	}
	return b
}

// trimSecretPrefixSuffix drops a truncated body's tail when it is the start of
// the key, cut by the size cap before redaction could see it whole.
func trimSecretPrefixSuffix(b []byte, secret string) []byte {
	for _, f := range secretForms(secret) {
		for k := min(len(f)-1, len(b)); k > 0; k-- {
			if bytes.HasSuffix(b, []byte(f[:k])) {
				return b[:len(b)-k]
			}
		}
	}
	return b
}
