package pluginhost

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"golang.org/x/sync/semaphore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// maxFetchBytes caps a brokered response body. Generous enough for the
	// images/JSON plugins legitimately fetch (weather-v2's full-disc sun image
	// is ~200 KB), small enough that a plugin can't use the host to pull huge
	// payloads into memory.
	maxFetchBytes = 8 << 20 // 8 MiB
	// fetchTimeout bounds the whole brokered request so a slow-loris origin
	// can't pin a host goroutine.
	fetchTimeout = 20 * time.Second
	// maxFetchHeaderBytes caps the total size of request headers a plugin may
	// set, so it can't smuggle a huge payload out via header values.
	maxFetchHeaderBytes = 8 << 10 // 8 KiB
	// maxFetchRedirects bounds the redirect chain the broker will follow. Each
	// hop is re-checked against the plugin's allow-list; the cap stops a
	// redirect loop from pinning a goroutine even within allow-listed hosts.
	maxFetchRedirects = 5
)

// In-flight bounds: a plugin holds at most maxFetchInFlightPerPlugin brokered
// fetches, and every fetch reserves its worst-case body (maxFetchBytes) from a
// host-wide budget, so plugins together cannot pin more than that in memory.
const (
	maxFetchInFlightPerPlugin = 4
	maxFetchInFlightBytes     = 16 * maxFetchBytes
)

var fetchBytesBudget = semaphore.NewWeighted(maxFetchInFlightBytes)

var fetchSlots = struct {
	sync.Mutex
	inFlight map[string]int
}{inFlight: map[string]int{}}

// acquireFetchSlot refuses a plugin already at its cap outright (no queue a
// flood could grow), then waits on the shared byte budget for as long as the
// request's ctx allows. The returned func releases both.
func acquireFetchSlot(ctx context.Context, pluginID string) (func(), error) {
	fetchSlots.Lock()
	if fetchSlots.inFlight[pluginID] >= maxFetchInFlightPerPlugin {
		fetchSlots.Unlock()
		return nil, status.Errorf(codes.ResourceExhausted, "at most %d fetches in flight per plugin", maxFetchInFlightPerPlugin)
	}
	fetchSlots.inFlight[pluginID]++
	fetchSlots.Unlock()
	releaseSlot := func() {
		fetchSlots.Lock()
		if fetchSlots.inFlight[pluginID]--; fetchSlots.inFlight[pluginID] <= 0 {
			delete(fetchSlots.inFlight, pluginID)
		}
		fetchSlots.Unlock()
	}
	if err := fetchBytesBudget.Acquire(ctx, maxFetchBytes); err != nil {
		releaseSlot()
		return nil, status.Error(codes.ResourceExhausted, "host fetch budget exhausted")
	}
	return func() {
		fetchBytesBudget.Release(maxFetchBytes)
		releaseSlot()
	}, nil
}

// errFetchRedirectOffList is returned by the redirect guard when a hop targets
// a host outside the plugin's allow-list. Wrapped in a *url.Error by the http
// client; detected with errors.Is.
var errFetchRedirectOffList = errors.New("redirect target not in external_fetch allow-list")

// errFetchRedirectCredentials refuses a hop whose URL carries userinfo: the
// client would turn it into an Authorization header the plugin never chose
// to send.
var errFetchRedirectCredentials = errors.New("redirect target carries credentials")

// checkHeaderBytes caps the total size of the headers a plugin sets.
func checkHeaderBytes(headers map[string]string) error {
	var n int
	for k, v := range headers {
		n += len(k) + len(v)
	}
	if n > maxFetchHeaderBytes {
		return status.Error(codes.InvalidArgument, "request headers too large")
	}
	return nil
}

// forwardingHeaders claim something about the client the request comes
// from. A plugin setting one would make a server that trusts it (a reverse
// proxy, a media server's LAN check) believe the request comes from
// elsewhere. The client IP headers of the common proxies and CDNs are
// listed too: a reverse proxy configured for one of them trusts it.
var forwardingHeaders = map[string]bool{
	"forwarded":                true,
	"x-real-ip":                true,
	"via":                      true,
	"host":                     true,
	"x-client-ip":              true,
	"x-cluster-client-ip":      true,
	"client-ip":                true,
	"true-client-ip":           true,
	"cf-connecting-ip":         true,
	"cf-connecting-ipv6":       true,
	"fastly-client-ip":         true,
	"x-original-forwarded-for": true,
}

// droppedPluginHeader reports a header a plugin may never set: Host, the
// forwarding headers, the operator's real-IP header and, on FetchLan, the
// name the key is injected under.
func droppedPluginHeader(name, realIPHeader, keyName string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if forwardingHeaders[lower] || strings.HasPrefix(lower, "x-forwarded-") {
		return true
	}
	if realIPHeader != "" && strings.EqualFold(lower, strings.TrimSpace(realIPHeader)) {
		return true
	}
	return keyName != "" && strings.EqualFold(lower, keyName)
}

// copyPluginHeaders sets the plugin's headers on dst, minus the dropped ones.
func copyPluginHeaders(dst http.Header, src map[string]string, realIPHeader, keyName string) {
	for k, v := range src {
		if droppedPluginHeader(k, realIPHeader, keyName) {
			continue
		}
		dst.Set(k, v)
	}
}

// errFetchClient is overridable in tests so the allow-list / validation logic
// can be exercised without real network I/O. Production leaves it nil, which
// selects the SSRF-safe client. NoProxy: the broker fetches untrusted,
// plugin-supplied URLs, so it must never route through an operator's
// HTTP(S)_PROXY - that would ship the real destination to the proxy and let a
// private/metadata target slip past the IP filter.
var newFetchClient = func() *http.Client { return ssrf.SafeHTTPClientNoProxy(fetchTimeout) }

// hostAllowed reports whether host (already lower-cased, no port) on port is
// covered by the plugin's external_fetch allow-list. An entry may be a bare
// host ("api.open-meteo.com") matched case-insensitively and exactly, or a
// wildcard ("*.example.com") matching any single-or-deeper subdomain but NOT
// the apex. A bare entry grants the standard web ports only (80 and 443); an
// entry with a ":port" suffix grants that port only. The SSRF dialer keeps
// private addresses out of reach but checks no port, so without this an entry
// would open every port of the host to the plugin.
func hostAllowed(host, port string, allowList []string) bool {
	if host == "" {
		return false
	}
	for _, raw := range allowList {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		// Split a ":port" suffix off the host. Bracketed IPv6 literals have no
		// bare-port ambiguity here.
		entryPort := ""
		if i := strings.LastIndex(entry, ":"); i > 0 && !strings.Contains(entry[i:], "]") {
			if p, err := netSplitPort(entry); err == nil {
				entry, entryPort = entry[:i], p
			}
		}
		if entryPort == "" {
			if port != "80" && port != "443" {
				continue
			}
		} else if port != entryPort {
			continue
		}
		if strings.HasPrefix(entry, "*.") {
			suffix := entry[1:] // ".example.com"
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
			continue
		}
		if host == entry {
			return true
		}
	}
	return false
}

// targetPort is the port a request to u dials: the explicit one, or the
// scheme's default.
func targetPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// netSplitPort reports an error unless entry ends in a numeric ":port".
func netSplitPort(entry string) (string, error) {
	i := strings.LastIndex(entry, ":")
	if i < 0 || i == len(entry)-1 {
		return "", errors.New("no port")
	}
	for _, r := range entry[i+1:] {
		if r < '0' || r > '9' {
			return "", errors.New("non-numeric port")
		}
	}
	return entry[i+1:], nil
}

// Fetch performs an outbound HTTP(S) request on behalf of an authenticated
// plugin. Direct plugin egress is cut at the sandbox, so this is the ONLY way
// out: the host validates the target against the plugin's external_fetch
// allow-list and dials through an SSRF-safe client (private/reserved IPs are
// rejected after DNS resolution, at connect time). Redirects are re-validated
// against BOTH the IP (dialer) and the allow-listed HOST (CheckRedirect), so a
// 302 to an off-list or internal target is refused. The host attaches none of
// its own credentials (no JWT, cookies, or internal tokens) so the plugin can
// never borrow the server's authority.
func (h *HostServer) Fetch(ctx context.Context, req *pluginv1.FetchRequest) (*pluginv1.FetchResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "pluginhost.Fetch")
	defer span.End()

	pluginID := pluginIDFromCtx(ctx)
	if pluginID == "" {
		return nil, status.Error(codes.Unauthenticated, "plugin not authenticated")
	}

	u, err := url.Parse(strings.TrimSpace(req.Url))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid url")
	}
	if u.User != nil {
		return nil, status.Error(codes.InvalidArgument, "credentials in the url are not allowed")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, status.Error(codes.InvalidArgument, "only http and https are allowed")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, status.Error(codes.InvalidArgument, "empty host")
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodHead {
		return nil, status.Error(codes.InvalidArgument, "only GET and HEAD are allowed")
	}

	p, err := h.plugins.GetByID(ctx, pluginID)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "plugin %s not found", pluginID)
	}
	if !p.Enabled {
		return nil, status.Error(codes.PermissionDenied, "plugin is disabled")
	}
	if !hostAllowed(host, targetPort(u), p.ExternalFetch) {
		// Indistinguishable-ish from a genuine denial; the plugin declared its
		// hosts at install, so this only trips on an off-list target.
		return nil, status.Errorf(codes.PermissionDenied, "host %q port %s not in external_fetch allow-list", host, targetPort(u))
	}

	if hdrErr := checkHeaderBytes(req.Headers); hdrErr != nil {
		return nil, hdrErr
	}

	release, err := acquireFetchSlot(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	defer release()

	httpReq, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "cannot build request")
	}
	// Host and the forwarding headers are the host's to set; auth headers
	// from the plugin are its own business (no ambient host creds).
	copyPluginHeaders(httpReq.Header, req.Headers, h.realIPHeader, "")

	// Re-apply the allow-list on EVERY redirect hop. The SSRF dialer re-checks
	// the resolved IP on each connect (so the internal network stays out of
	// reach) but never re-checks the HOST or the port, so without this a 302 from an
	// allow-listed open-redirect to an arbitrary external host would let a
	// plugin exfiltrate anywhere - defeating the whole point of the allow-list.
	client := newFetchClient()
	guarded := *client
	allow := p.ExternalFetch
	guarded.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxFetchRedirects {
			return errors.New("stopped after too many redirects")
		}
		if req.URL.User != nil {
			return errFetchRedirectCredentials
		}
		if !hostAllowed(strings.ToLower(req.URL.Hostname()), targetPort(req.URL), allow) {
			return errFetchRedirectOffList
		}
		return nil
	}

	resp, err := guarded.Do(httpReq)
	if err != nil {
		if errors.Is(err, errFetchRedirectOffList) {
			return nil, status.Error(codes.PermissionDenied, "redirect target not in external_fetch allow-list")
		}
		if errors.Is(err, errFetchRedirectCredentials) {
			return nil, status.Error(codes.PermissionDenied, "redirect target carries credentials")
		}
		// The SSRF dialer rejects private/reserved IPs here; surface a clean
		// error without leaking internal addresses.
		if errors.Is(err, ssrf.ErrBlockedPrivateIP) {
			return nil, status.Error(codes.PermissionDenied, "target resolves to a blocked address")
		}
		return nil, status.Errorf(codes.Unavailable, "fetch failed: %v", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxFetchBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "read body failed: %v", err)
	}
	truncated := false
	if len(body) > maxFetchBytes {
		body = body[:maxFetchBytes]
		truncated = true
	}

	respHeaders := make(map[string]string, len(resp.Header))
	for k := range resp.Header {
		respHeaders[k] = resp.Header.Get(k)
	}

	return &pluginv1.FetchResponse{
		StatusCode: int32(resp.StatusCode),
		Headers:    respHeaders,
		Body:       body,
		Truncated:  truncated,
	}, nil
}
