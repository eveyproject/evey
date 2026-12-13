package automation

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/landest"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// The webhook headers, the same as the webhooks'.
const (
	signatureHeader   = "X-Evey-Signature"
	signatureV2Header = "X-Evey-Signature-V2"
	timestampHeader   = "X-Evey-Timestamp"
	deliveryHeader    = "X-Evey-Delivery"
)

// maxDrainBytes is what is read of a response before closing it: never
// stored, never shown.
const maxDrainBytes = 64 << 10

// eventFacts are what one event says to the filters and the variables.
type eventFacts struct {
	name      string
	payload   any
	request   *mediarequest.Request
	mediaType string
	libraryID string
	userID    string
	at        time.Time
}

// triggerMatches: the trigger names the event, or it is "request approved"
// and the event answers a request with approved.
func triggerMatches(trigger string, ev shared.Event) bool {
	if trigger == automation.TriggerRequestApproved {
		a, ok := ev.(mediarequest.RequestAnswered)
		return ok && a.Status == mediarequest.StatusApproved
	}
	return trigger == ev.EventName()
}

func requestIDOf(ev shared.Event) string {
	switch e := ev.(type) {
	case mediarequest.RequestCreated:
		return e.RequestID
	case mediarequest.RequestAnswered:
		return e.RequestID
	case mediarequest.RequestAvailable:
		return e.RequestID
	}
	return ""
}

// facts reads the event: a media request event through its request, any
// other through the fields of its payload.
func (f *eventFacts) requestID() string {
	if f.request == nil {
		return ""
	}
	return f.request.ID
}

func (s *Service) facts(ctx context.Context, ev shared.Event) *eventFacts {
	f := &eventFacts{name: ev.EventName(), payload: ev, at: s.now()}
	if rid := requestIDOf(ev); rid != "" && s.requests != nil {
		if r, err := s.requests.GetByID(ctx, rid); err == nil {
			f.request = r
			f.mediaType = string(r.MediaType)
			f.userID = r.UserID
		}
		return f
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return f
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return f
	}
	str := func(k string) string {
		v, _ := m[k].(string)
		return v
	}
	f.libraryID = str("LibraryID")
	f.userID = str("UserID")
	f.mediaType = str("MediaType")
	if f.mediaType == "" {
		f.mediaType = str("Type")
	}
	return f
}

func filterMatches(flt automation.Filter, f *eventFacts) bool {
	if flt.MediaType != "" {
		mt := f.mediaType
		switch mt {
		case "series", "season", "episode":
			mt = "tv"
		case "track", "album":
			mt = "music"
		}
		if mt != flt.MediaType {
			return false
		}
	}
	if flt.LibraryID != "" && f.libraryID != flt.LibraryID {
		return false
	}
	if flt.UserID != "" && f.userID != flt.UserID {
		return false
	}
	return true
}

// stopDispatchTimeout bounds the dispatch of an event delivered while the bus
// stops.
const stopDispatchTimeout = 10 * time.Second

func (s *Service) handleEvent(ctx context.Context, ev shared.Event) {
	// The bus cancels its context before it hands out the events it still
	// holds when it stops. Those are matched and written to the durable queue
	// all the same, off that cancellation: a clean stop loses no send, the
	// next start delivers it.
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), stopDispatchTimeout)
		defer cancel()
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		s.log.Error("automation: list failed, the event triggers nothing", "event", ev.EventName(), "err", err)
		return
	}
	var f *eventFacts
	var vars automation.Vars
	for _, a := range all {
		if !a.Enabled || !triggerMatches(a.Trigger, ev) {
			continue
		}
		if f == nil {
			f = s.facts(ctx, ev)
		}
		if !filterMatches(a.Filter, f) {
			continue
		}
		if vars == nil {
			vars = s.variables(ctx, f)
		}
		s.enqueue(ctx, a, f, vars)
	}
}

// variables fills in every variable for the event. The TMDB lookup (IMDb,
// TVDB, seasons) runs once per event, only for a movie or series request.
func (s *Service) variables(ctx context.Context, f *eventFacts) automation.Vars {
	v := automation.Vars{
		"event":       {Text: f.name},
		"occurred_at": {Text: f.at.UTC().Format(time.RFC3339)},
	}
	if raw, err := json.Marshal(f.payload); err == nil {
		v["payload"] = automation.Value{Text: string(raw), Raw: true}
	}
	r := f.request
	if r == nil {
		return v
	}
	v["request_id"] = automation.Value{Text: r.ID}
	v["title"] = automation.Value{Text: r.Title}
	v["media_type"] = automation.Value{Text: string(r.MediaType)}
	if r.Year != nil {
		v["year"] = automation.Value{Text: strconv.Itoa(*r.Year)}
	}
	if s.users != nil {
		v["requested_by"] = automation.Value{Text: s.users.UserName(ctx, r.UserID)}
	}
	seasons := "[]"
	switch r.Provider {
	case "tmdb":
		// The id comes from the requester's client: only digits are an id, so
		// an unquoted {{tmdb_id}} can never become an object or a list.
		if !digits(r.ProviderID) {
			break
		}
		v["tmdb_id"] = automation.Value{Text: r.ProviderID}
		if s.externals != nil {
			imdb, tvdb, ss, err := s.externals.ExternalIDs(ctx, r.ProviderID, r.MediaType)
			if err != nil {
				s.log.Warn("automation: external ids lookup failed", "request", r.ID, "err", err)
			}
			if imdb != "" {
				v["imdb_id"] = automation.Value{Text: imdb}
			}
			if tvdb != "" {
				v["tvdb_id"] = automation.Value{Text: tvdb}
			}
			if b, err := json.Marshal(ss); err == nil && len(ss) > 0 {
				seasons = string(b)
			}
		}
	case "imdb":
		if strings.HasPrefix(r.ProviderID, "tt") && digits(r.ProviderID[2:]) {
			v["imdb_id"] = automation.Value{Text: r.ProviderID}
		}
	case "musicbrainz":
		if mediarequest.IsMusicBrainzID(r.ProviderID) {
			v["musicbrainz_id"] = automation.Value{Text: r.ProviderID}
		}
	}
	v["seasons"] = automation.Value{Text: seasons, Raw: true}
	return v
}

// testFacts is the synthetic event of a Test click: obviously fake values,
// so a tool that acts on them adds nothing real.
func (s *Service) testFacts(a *automation.Automation) (*eventFacts, automation.Vars) {
	f := &eventFacts{name: automation.TestEvent, at: s.now(),
		payload: map[string]string{"message": "This is a test event from Evey", "trigger": a.Trigger}}
	v := automation.Vars{
		"event":          {Text: automation.TestEvent},
		"occurred_at":    {Text: f.at.UTC().Format(time.RFC3339)},
		"payload":        {Text: `{"message":"This is a test event from Evey"}`, Raw: true},
		"request_id":     {Text: "req-test"},
		"title":          {Text: "Evey test"},
		"media_type":     {Text: "movie"},
		"year":           {Text: "2000"},
		"requested_by":   {Text: "evey-test"},
		"tmdb_id":        {Text: "0"},
		"tvdb_id":        {Text: "0"},
		"imdb_id":        {Text: "tt0000000"},
		"musicbrainz_id": {Text: "00000000-0000-0000-0000-000000000000"},
		"seasons":        {Text: "[]", Raw: true},
	}
	return f, v
}

// TestResult is a Test's outcome: the status code, never the response body.
type TestResult struct {
	StatusCode int
	Error      string
	DurationMS int64
}

// Test sends a synthetic event through the same path as a real one, once,
// outside the queue.
func (s *Service) Test(ctx context.Context, id string) (*TestResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.automation.Test")
	defer span.End()
	if s.demo {
		return nil, ErrDemo
	}
	a, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	f, vars := s.testFacts(a)
	start := time.Now()
	deliveryID := uuid.New().String()
	res := s.attempt(ctx, a, f, vars, deliveryID, nil)
	d := &automation.Delivery{ID: deliveryID, Event: f.name, Test: true, Attempts: 1,
		StatusCode: res.code, Error: res.errText(), Outcome: res.outcome()}
	s.record(ctx, a, d, "")
	return &TestResult{StatusCode: d.StatusCode, Error: d.Error, DurationMS: time.Since(start).Milliseconds()}, nil
}

// PreviewSecret stands for the key in a preview: the real one is never shown.
const PreviewSecret = "hidden-key"

// previewAtSend stands for a header whose value exists only at a real send.
const previewAtSend = "(set when sent)"

// PreviewHeader is one header of a previewed request.
type PreviewHeader struct{ Name, Value string }

// PreviewResult is the request an automation would send for a sample event,
// or why it cannot be built once the variables are filled in.
type PreviewResult struct {
	Method  string
	URL     string
	Headers []PreviewHeader
	Body    string
	Error   string
}

// Preview renders the request the typed form would send for the sample event
// of a Test. Nothing is resolved, sent or stored, and the key is replaced by
// PreviewSecret.
func (s *Service) Preview(ctx context.Context, in SaveInput) (*PreviewResult, error) {
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "preview"
	}
	a, _, err := s.draft(in)
	if err != nil {
		return nil, err
	}
	secret := ""
	if a.Action == automation.ActionWebhook || a.InjectMode != automation.InjectNone {
		secret = PreviewSecret
	}
	f, vars := s.testFacts(a)
	req, err := s.build(ctx, a, f, vars, previewAtSend, secret)
	if perm := (permanentError{}); errors.As(err, &perm) {
		return &PreviewResult{Method: a.Method, Error: perm.msg}, nil
	}
	if err != nil {
		return nil, err
	}
	for _, h := range []string{signatureHeader, signatureV2Header, timestampHeader} {
		if req.Header.Get(h) != "" {
			req.Header.Set(h, previewAtSend)
		}
	}
	out := &PreviewResult{Method: req.Method, URL: req.URL.String()}
	for name, values := range req.Header {
		for _, v := range values {
			out.Headers = append(out.Headers, PreviewHeader{Name: name, Value: v})
		}
	}
	slices.SortFunc(out.Headers, func(x, y PreviewHeader) int { return strings.Compare(x.Name, y.Name) })
	if req.Body != nil && req.Body != http.NoBody {
		b, rerr := io.ReadAll(req.Body)
		if rerr != nil {
			return nil, rerr
		}
		out.Body = string(b)
	}
	return out, nil
}

// attemptResult is one attempt: the status code, or the error and whether a
// connection to the tool was made first.
type attemptResult struct {
	code      int
	err       error
	connected bool
}

func (r attemptResult) delivered() bool { return r.err == nil && r.code >= 200 && r.code < 300 }

// retryable: nothing of the request left the server, or it did and the
// method is idempotent. A tool that answered is retried only on 5xx or 429,
// and only for an idempotent method: a POST it answered 500 to may have
// been acted on.
func (r attemptResult) retryable(idempotent bool) bool {
	if r.err != nil {
		if perm, ok := errors.AsType[permanentError](r.err); ok {
			return perm.msg == ""
		}
		return !r.connected || idempotent
	}
	return idempotent && (r.code >= 500 || r.code == http.StatusTooManyRequests)
}

func (r attemptResult) outcome() string {
	switch {
	case r.delivered():
		return automation.OutcomeDelivered
	case r.err != nil && r.connected:
		return automation.OutcomeUncertain
	}
	return automation.OutcomeFailed
}

func (r attemptResult) errText() string {
	if r.err != nil {
		return r.err.Error()
	}
	if r.code < 200 || r.code >= 300 {
		return "HTTP " + strconv.Itoa(r.code)
	}
	return ""
}

// record writes one outcome in the history and, for "request approved", on
// the request.
func (s *Service) record(ctx context.Context, a *automation.Automation, d *automation.Delivery, requestID string) {
	if d.ID == "" {
		d.ID = uuid.New().String()
	}
	d.AutomationID = a.ID
	d.SentAt = s.now()
	d.RequestID = requestID
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.deliveries.Create(wctx, d); err != nil {
		s.log.Warn("automation: store delivery failed", "automation", a.ID, "err", err)
	}
	// Only "request approved" writes on the request: it is the send of the
	// request to a tool. A notification on another request event (created,
	// available) must not replace which tool the request went to.
	if requestID != "" && !d.Test && s.followUp != nil && a.Trigger == automation.TriggerRequestApproved {
		o := mediarequest.Outcome{AutomationID: a.ID, AutomationName: a.Name, StatusCode: d.StatusCode, Error: d.Error, SentAt: d.SentAt}
		if err := s.followUp.SetOutcome(wctx, requestID, o); err != nil {
			s.log.Warn("automation: store request outcome failed", "request", requestID, "err", err)
		}
	}
}

// permanentError is a refusal no retry changes.
type permanentError struct{ msg string }

func (e permanentError) Error() string { return e.msg }

func permanent(msg string) error { return permanentError{msg: msg} }

// build renders the request of one send: method, URL on the stored origin,
// headers and body.
func (s *Service) build(ctx context.Context, a *automation.Automation, f *eventFacts, vars automation.Vars, deliveryID, secret string) (*http.Request, error) {
	path := automation.RenderPath(a.PathTemplate, vars)
	if checkPath(path) != nil {
		return nil, permanent("the path is invalid once filled in")
	}
	u, err := url.Parse(a.Scheme + "://" + net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) + path)
	if err != nil || !strings.EqualFold(u.Scheme, a.Scheme) || !strings.EqualFold(u.Hostname(), a.Host) ||
		u.Port() != strconv.Itoa(a.Port) || u.User != nil {
		return nil, permanent("the path is invalid once filled in")
	}
	if a.InjectName != "" && u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if strings.EqualFold(k, a.InjectName) {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	if a.InjectMode == automation.InjectQuery && secret != "" {
		q := u.Query()
		q.Set(a.InjectName, injectValue(a.InjectTemplate, secret))
		u.RawQuery = q.Encode()
	}

	var body []byte
	contentType := ""
	for k, v := range a.Headers {
		if strings.EqualFold(k, "Content-Type") {
			contentType = v
		}
	}
	if a.Action == automation.ActionWebhook {
		body, err = json.Marshal(map[string]any{"event": f.name, "payload": f.payload})
		if err != nil {
			return nil, permanent("cannot encode the payload")
		}
		contentType = "application/json"
	} else if a.BodyTemplate != "" {
		ct := strings.ToLower(contentType)
		isJSON := contentType == "" || strings.Contains(ct, "json")
		isForm := strings.Contains(ct, "application/x-www-form-urlencoded")
		rendered, rerr := automation.RenderBody(a.BodyTemplate, vars, isJSON, isForm)
		if rerr != nil {
			return nil, permanent(rerr.Error())
		}
		body = []byte(rendered)
		if contentType == "" {
			contentType = "application/json"
		}
	}
	req, err := http.NewRequestWithContext(ctx, a.Method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, permanent("cannot build the request")
	}
	if body == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	for k, v := range a.Headers {
		if reservedHeader(k, s.realIPHeader) {
			continue
		}
		req.Header.Set(k, v)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", "Evey-Automation")
	// The same id at every attempt and at a manual resend, so a tool can
	// drop a send it already acted on.
	req.Header.Set(deliveryHeader, deliveryID)
	if a.InjectMode == automation.InjectHeader && secret != "" {
		req.Header.Set(a.InjectName, injectValue(a.InjectTemplate, secret))
	}
	if a.Action == automation.ActionWebhook {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set(signatureHeader, sign(secret, body))
		req.Header.Set(signatureV2Header, signV2(secret, ts, deliveryID, body))
		req.Header.Set(timestampHeader, ts)
	}
	return req, nil
}

func digits(s string) bool {
	if s == "" || len(s) > 12 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func injectValue(tmpl, secret string) string {
	if tmpl == "" {
		return secret
	}
	return strings.Replace(tmpl, "{key}", secret, 1)
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return fmt.Sprintf("sha256=%x", mac.Sum(nil))
}

func signV2(secret, timestamp, deliveryID string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + deliveryID + "."))
	mac.Write(body)
	return fmt.Sprintf("sha256=%x", mac.Sum(nil))
}

// client returns the client of the automation's network. A pinned LAN name
// is resolved again first: when it no longer answers the confirmed address
// nothing is sent until the administrator confirms again.
func (s *Service) client(ctx context.Context, a *automation.Automation) (*http.Client, error) {
	if a.Network == automation.NetworkPublic {
		c := *s.newPublicClient(s.attemptTO)
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return &c, nil
	}
	opts := landest.Refused.Hold(ssrf.LanOptions{Port: a.Port, CertSHA256: a.CertSHA256, Timeout: s.attemptTO, InterfaceAddrs: s.ownIPs})
	if a.DynamicDNS {
		// Resolved now, recognized as that container, and that address only
		// is dialed for this send, held to the server's own networks.
		nets, err := ssrf.OwnNetworks(s.ownIPs)
		if err != nil || len(nets) == 0 {
			return nil, permanent("refused by the local network policy")
		}
		in := s.inspector()
		ips, rerr := in.Lookup(ctx, a.Host)
		if rerr != nil {
			return nil, errors.New("the destination's name does not resolve")
		}
		opts.IP = in.Container(ctx, a.Host, ips)
		if opts.IP == nil {
			return nil, permanent("the destination's name is no container of the server's networks")
		}
		opts.Within = nets
	} else {
		pinned := net.ParseIP(a.PinnedIP)
		if pinned == nil {
			return nil, permanent(ErrAddressMoved.Error())
		}
		ips, err := s.inspector().Lookup(ctx, a.Host)
		if err != nil {
			// A resolver that does not answer is no move: the send is retried.
			return nil, errors.New("the destination's name does not resolve")
		}
		if !slices.ContainsFunc(ips, pinned.Equal) {
			return nil, permanent(ErrAddressMoved.Error())
		}
		opts.IP = pinned
	}
	c := *s.newLanClient(opts)
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c, nil
}

// attempt performs one attempt; the response body is drained and dropped.
// onConnect runs once a connection to the tool is established, before any
// byte of the request is written: the queue records there that the request
// may reach the tool. When it fails, the connection is closed unused.
func (s *Service) attempt(ctx context.Context, a *automation.Automation, f *eventFacts, vars automation.Vars, deliveryID string, onConnect func() error) attemptResult {
	if s.demo {
		return attemptResult{err: permanent(ErrDemo.Error())}
	}
	secret := ""
	if a.Secret != "" {
		plain, ok := s.openSecret(a)
		if !ok {
			return attemptResult{err: permanent("the key cannot be decrypted: type it again")}
		}
		secret = plain
	}
	c, err := s.client(ctx, a)
	if err != nil {
		return attemptResult{err: err}
	}
	actx, cancel := context.WithTimeout(ctx, s.attemptTO)
	defer cancel()
	var mu sync.Mutex
	connected := false
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if onConnect != nil {
			if merr := onConnect(); merr != nil {
				s.log.Error("automation: cannot record the connection, nothing sent", "automation", a.ID, "err", merr)
				_ = info.Conn.Close()
				return
			}
		}
		mu.Lock()
		connected = true
		mu.Unlock()
	}}
	req, err := s.build(httptrace.WithClientTrace(actx, trace), a, f, vars, deliveryID, secret)
	if err != nil {
		return attemptResult{err: err}
	}
	resp, err := c.Do(req)
	mu.Lock()
	res := attemptResult{connected: connected}
	mu.Unlock()
	if err != nil {
		res.err = sendError(err, secret)
		return res
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
	_ = resp.Body.Close()
	res.code = resp.StatusCode
	return res
}

// sendError says why a send failed without the URL (Go's url.Error carries
// it, query and key included) and without the key.
func sendError(err error, secret string) error {
	switch {
	case errors.Is(err, ssrf.ErrLanRefused):
		return permanent("refused by the local network policy")
	case errors.Is(err, ssrf.ErrBlockedPrivateIP):
		return permanent("refused: the address is private or reserved")
	case errors.Is(err, ssrf.ErrLanPinMismatch):
		return permanent("the certificate does not match the confirmed key")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("timed out")
	}
	cause := err
	if ue, ok := errors.AsType[*url.Error](err); ok {
		cause = ue.Err
	}
	msg := "connection failed"
	if cause != nil {
		m := cause.Error()
		if secret != "" {
			m = strings.ReplaceAll(m, secret, "[redacted]")
			m = strings.ReplaceAll(m, url.QueryEscape(secret), "[redacted]")
		}
		msg += ": " + m
	}
	return errors.New(msg)
}
