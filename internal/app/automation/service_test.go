package automation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

type memRepo struct {
	mu   sync.Mutex
	all  map[string]*automation.Automation
	sent []*automation.Delivery
}

func newMemRepo() *memRepo { return &memRepo{all: map[string]*automation.Automation{}} }

func (m *memRepo) List(context.Context) ([]*automation.Automation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*automation.Automation{}
	for _, a := range m.all {
		c := *a
		out = append(out, &c)
	}
	return out, nil
}

func (m *memRepo) Get(_ context.Context, id string) (*automation.Automation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.all[id]
	if !ok {
		return nil, automation.ErrNotFound
	}
	c := *a
	return &c, nil
}

func (m *memRepo) Upsert(_ context.Context, a *automation.Automation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *a
	m.all[a.ID] = &c
	return nil
}

func (m *memRepo) SetEnabled(_ context.Context, id string, en bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.all[id].Enabled = en
	return nil
}

func (m *memRepo) Delete(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.all[id]
	delete(m.all, id)
	return ok, nil
}

func (m *memRepo) Create(_ context.Context, d *automation.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, d)
	return nil
}

func (m *memRepo) ListByAutomation(_ context.Context, id string, _ int) ([]*automation.Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*automation.Delivery
	for _, d := range m.sent {
		if d.AutomationID == id {
			out = append(out, d)
		}
	}
	return out, nil
}

type memRequests struct {
	mu       sync.Mutex
	reqs     map[string]*mediarequest.Request
	outcomes map[string]mediarequest.Outcome
}

func (m *memRequests) GetByID(_ context.Context, id string) (*mediarequest.Request, error) {
	r, ok := m.reqs[id]
	if !ok {
		return nil, mediarequest.ErrNotFound
	}
	return r, nil
}

func (m *memRequests) SetOutcome(_ context.Context, id string, o mediarequest.Outcome) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outcomes[id] = o
	return nil
}

func (m *memRequests) MarkAvailable(context.Context, string, string, time.Time) (bool, error) {
	return false, nil
}

type fixedExternals struct{}

func (fixedExternals) ExternalIDs(context.Context, string, mediarequest.MediaType) (string, string, []int, error) {
	return "tt1375666", "81189", []int{1, 2}, nil
}

// lanIP is the address the fake resolver answers for the LAN names.
var lanIP = net.ParseIP("192.168.50.10")

func noOwnIPs() ([]net.Addr, error) {
	return []net.Addr{&net.IPNet{IP: net.ParseIP("172.30.0.5"), Mask: net.CIDRMask(16, 32)}}, nil
}

type harness struct {
	svc      *Service
	repo     *memRepo
	requests *memRequests
	resolve  map[string][]net.IP
	mu       sync.Mutex
	server   *httptest.Server
	// dialed is every address the test client connected to.
	dialed []string
}

// newHarness builds a service whose clients reach the test server whatever
// the address they were asked for, and record that address.
func newHarness(t *testing.T, handler http.HandlerFunc) *harness {
	t.Helper()
	h := &harness{repo: newMemRepo(), resolve: map[string][]net.IP{
		"radarr.lan":  {lanIP},
		"public.test": {net.ParseIP("93.184.216.34")},
	}}
	h.requests = &memRequests{reqs: map[string]*mediarequest.Request{}, outcomes: map[string]mediarequest.Outcome{}}
	h.server = httptest.NewServer(handler)
	t.Cleanup(h.server.Close)
	target := h.server.Listener.Addr().String()
	client := func(pinned net.IP, port int) *http.Client {
		return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if pinned != nil {
				addr = net.JoinHostPort(pinned.String(), strconv.Itoa(port))
			}
			h.mu.Lock()
			h.dialed = append(h.dialed, addr)
			h.mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, network, target)
		}}}
	}
	h.svc = NewService(h.repo, h.repo, nil,
		WithRequests(h.requests, h.requests),
		WithExternalIDs(fixedExternals{}),
		WithResolver(func(_ context.Context, host string) ([]net.IP, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if ips, ok := h.resolve[host]; ok {
				return ips, nil
			}
			return nil, errors.New("no such host")
		}),
		WithProber(func(context.Context, Target, net.IP, string) (*x509.Certificate, error) { return nil, nil }),
		WithDockerDNS(func() bool { return false }),
		WithInterfaceAddrs(noOwnIPs),
		WithRetryDelays(nil),
		WithClients(
			func(o ssrf.LanOptions) *http.Client { return client(o.IP, o.Port) },
			func(time.Duration) *http.Client { return client(nil, 0) },
		),
	)
	return h
}

func (h *harness) save(t *testing.T, in SaveInput) *automation.Automation {
	t.Helper()
	if in.Name == "" {
		in.Name = "test"
	}
	if in.Trigger == "" {
		in.Trigger = automation.TriggerRequestApproved
	}
	in.Enabled = true
	res, err := h.svc.Save(context.Background(), in)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	return res.Current
}

func TestParseTarget_RefusesWhatCouldNameAnotherServer(t *testing.T) {
	for _, raw := range []string{
		"http://user:pw@radarr.lan/api", "http://radarr.lan/#frag", "http://{{title}}.lan/", "ftp://radarr.lan/",
		"http://radarr.lan//evil.example/", "http://2130706433/", "http://0x7f000001/", "http://radarr.lan:0/",
		"http://radarr.lan:/", "http://radarr.lan/a\\b", "http://radarr.lan/a b", "http://radarr.lan./",
		"http://radarr.lan/{{secret}}", "radarr.lan/api",
	} {
		if _, err := ParseTarget(raw); err == nil {
			t.Errorf("ParseTarget(%q) accepted", raw)
		}
	}
	got, err := ParseTarget("HTTP://Radarr.LAN:7878/api/v3/movie?x={{tmdb_id}}")
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheme != "http" || got.Host != "radarr.lan" || got.Port != 7878 || got.Path != "/api/v3/movie?x={{tmdb_id}}" {
		t.Fatalf("got %+v", got)
	}
}

func TestPlace_ClassifiesAndRefuses(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.resolve["loop.lan"] = []net.IP{net.ParseIP("127.0.0.1")}
	h.resolve["mixed.lan"] = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.0.0.7")}
	ctx := context.Background()
	cases := map[string]struct {
		network string
		err     error
	}{
		"radarr.lan":               {network: automation.NetworkLAN},
		"public.test":              {network: automation.NetworkPublic},
		"10.1.2.3":                 {network: automation.NetworkLAN},
		"mixed.lan":                {network: automation.NetworkLAN},
		"127.0.0.1":                {err: ErrAddressRefused},
		"::1":                      {err: ErrAddressRefused},
		"169.254.169.254":          {err: ErrAddressRefused},
		"fe80::1":                  {err: ErrAddressRefused},
		"::ffff:127.0.0.1":         {err: ErrAddressRefused},
		"0.0.0.0":                  {err: ErrAddressRefused},
		"172.30.0.5":               {err: ErrAddressRefused}, // the container's own address
		"100.100.100.200":          {err: ErrAddressRefused},
		"metadata.google.internal": {err: ErrAddressRefused},
		"loop.lan":                 {err: ErrAddressRefused},
		"nowhere.lan":              {err: ErrResolveFailed},
	}
	for host, c := range cases {
		p, err := h.svc.place(ctx, host)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%s: err = %v, want %v", host, err, c.err)
			}
			continue
		}
		if err != nil || p.Network != c.network {
			t.Errorf("%s: placement %+v err %v, want %s", host, p, err, c.network)
		}
	}
}

func TestSave_LANNeedsTheConfirmedAddress(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	_, err := h.svc.Save(context.Background(), SaveInput{Name: "x", Trigger: "media.item.added", Action: automation.ActionWebhook,
		URL: "http://radarr.lan:7878/hook", Secret: "s3cret-value"})
	if !errors.Is(err, ErrIPChanged) {
		t.Fatalf("no confirmation: err = %v, want ErrIPChanged", err)
	}
	_, err = h.svc.Save(context.Background(), SaveInput{Name: "x", Trigger: "media.item.added", Action: automation.ActionWebhook,
		URL: "http://radarr.lan:7878/hook", Secret: "s3cret-value", ConfirmedIP: "192.168.50.11"})
	if !errors.Is(err, ErrIPChanged) {
		t.Fatalf("other address: err = %v, want ErrIPChanged", err)
	}
	a := h.save(t, SaveInput{Trigger: "media.item.added", Action: automation.ActionWebhook,
		URL: "http://radarr.lan:7878/hook", Secret: "s3cret-value", ConfirmedIP: "192.168.50.10"})
	if a.Network != automation.NetworkLAN || a.PinnedIP != "192.168.50.10" {
		t.Fatalf("stored %+v", a)
	}
}

func TestSave_RefusesClientAddressHeadersAndUnknownVariables(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.svc.realIPHeader = "CF-Connecting-IP"
	base := SaveInput{Name: "x", Trigger: automation.TriggerRequestApproved, Action: automation.ActionHTTP, Method: "POST",
		URL: "http://public.test/api"}
	for _, name := range []string{"X-Forwarded-For", "x-real-ip", "Forwarded", "Host", "cf-connecting-ip", "X-Evey-Signature", "Bad Name"} {
		in := base
		in.Headers = map[string]string{name: "1.2.3.4"}
		if _, err := h.svc.Save(context.Background(), in); !errors.Is(err, ErrInvalidHeader) {
			t.Errorf("header %q: err = %v, want ErrInvalidHeader", name, err)
		}
	}
	in := base
	in.Headers = map[string]string{"X-Note": "a\r\nX-Injected: 1"}
	if _, err := h.svc.Save(context.Background(), in); !errors.Is(err, ErrInvalidHeader) {
		t.Errorf("CRLF header value accepted: %v", err)
	}
	in = base
	in.BodyTemplate = `{"k":"{{api_key}}"}`
	if _, err := h.svc.Save(context.Background(), in); !errors.Is(err, ErrUnknownVariable) {
		t.Errorf("unknown variable: err = %v", err)
	}
	in = base
	in.InjectMode, in.InjectName = automation.InjectHeader, "X-Forwarded-For"
	in.Secret = "k"
	if _, err := h.svc.Save(context.Background(), in); !errors.Is(err, ErrInvalidInject) {
		t.Errorf("key under a client address header: err = %v", err)
	}
}

func TestSave_StoredKeyFollowsOnlyTheSameServer(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.resolve["other.lan"] = []net.IP{net.ParseIP("192.168.50.20")}
	a := h.save(t, SaveInput{Action: automation.ActionHTTP, Method: "POST", URL: "http://radarr.lan:7878/api",
		InjectMode: "header", InjectName: "X-Api-Key", Secret: "radarr-key-123", ConfirmedIP: "192.168.50.10"})
	in := SaveInput{ID: a.ID, Name: "renamed", Trigger: a.Trigger, Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/api/v3", InjectMode: "header", InjectName: "X-Api-Key", ConfirmedIP: "192.168.50.10"}
	if _, err := h.svc.Save(context.Background(), in); err != nil {
		t.Fatalf("same server, no key typed: %v", err)
	}
	in.URL, in.ConfirmedIP = "http://other.lan:7878/api", "192.168.50.20"
	if _, err := h.svc.Save(context.Background(), in); !errors.Is(err, ErrSecretRequired) {
		t.Fatalf("other server kept the key: err = %v", err)
	}
}

func approvedEvent() mediarequest.RequestAnswered {
	return mediarequest.RequestAnswered{RequestID: "req-1", Status: mediarequest.StatusApproved, Title: "Inception"}
}

func addRequest(h *harness, mt mediarequest.MediaType) {
	y := 2010
	h.requests.reqs["req-1"] = &mediarequest.Request{ID: "req-1", UserID: "usr-1", MediaType: mt, Provider: "tmdb",
		ProviderID: "27205", Title: `Inception "director's cut"`, Year: &y, Status: mediarequest.StatusApproved}
}

func TestDispatch_RequestActionFillsVariablesInjectsKeyAndRecordsOutcome(t *testing.T) {
	var got struct {
		method, path, key, ua string
		fwd                   []string
		body                  map[string]any
	}
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path, got.key, got.ua = r.Method, r.URL.RequestURI(), r.Header.Get("X-Api-Key"), r.UserAgent()
		got.fwd = []string{r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-Ip"), r.Header.Get("Forwarded")}
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "secret response body")
	})
	addRequest(h, mediarequest.MediaTypeTV)
	a := h.save(t, SaveInput{Action: automation.ActionHTTP, Method: "POST", URL: "http://radarr.lan:7878/api/v3/series?src={{title}}",
		Headers: map[string]string{"Content-Type": "application/json"},
		BodyTemplate: `{"title":"{{title}}","tmdbId":{{tmdb_id}},"tvdbId":{{tvdb_id}},"imdb":"{{imdb_id}}","year":{{year}},` +
			`"seasons":{{seasons}},"type":"{{media_type}}","by":"{{requested_by}}","req":"{{request_id}}"}`,
		InjectMode: "header", InjectName: "X-Api-Key", Secret: "radarr-key-123", ConfirmedIP: "192.168.50.10",
		Filter: automation.Filter{MediaType: "tv"}})

	h.svc.handleEvent(context.Background(), approvedEvent())
	h.svc.Wait()

	if got.method != http.MethodPost || got.key != "radarr-key-123" || got.ua != "Evey-Automation" {
		t.Fatalf("request %+v", got)
	}
	if got.path != "/api/v3/series?src=Inception+%22director%27s+cut%22" {
		t.Fatalf("path %q", got.path)
	}
	if got.fwd[0] != "" || got.fwd[1] != "" || got.fwd[2] != "" {
		t.Fatalf("client address headers sent: %v", got.fwd)
	}
	if got.body["tvdbId"] != float64(81189) || got.body["tmdbId"] != float64(27205) || got.body["imdb"] != "tt1375666" ||
		got.body["title"] != `Inception "director's cut"` || fmt.Sprint(got.body["seasons"]) != "[1 2]" || got.body["req"] != "req-1" {
		t.Fatalf("body %v", got.body)
	}
	o := h.requests.outcomes["req-1"]
	if o.AutomationID != a.ID || o.StatusCode != http.StatusCreated || o.Error != "" {
		t.Fatalf("outcome %+v", o)
	}
	if len(h.dialed) != 1 || h.dialed[0] != "192.168.50.10:7878" {
		t.Fatalf("dialed %v, want only the pinned address", h.dialed)
	}
	if d := h.repo.sent; len(d) != 1 || d[0].StatusCode != 201 || d[0].RequestID != "req-1" {
		t.Fatalf("history %+v", d)
	}
}

func TestDispatch_FilterAndTriggerKeepOtherEventsOut(t *testing.T) {
	hits := 0
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { hits++ })
	addRequest(h, mediarequest.MediaTypeMovie)
	h.save(t, SaveInput{Action: automation.ActionHTTP, Method: "POST", URL: "http://public.test/x", Filter: automation.Filter{MediaType: "tv"}})
	h.svc.handleEvent(context.Background(), approvedEvent())
	rejected := approvedEvent()
	rejected.Status = mediarequest.StatusRejected
	h.svc.handleEvent(context.Background(), rejected)
	h.svc.Wait()
	if hits != 0 {
		t.Fatalf("hits = %d, want 0 (movie against a tv filter, then a rejection)", hits)
	}
}

func TestDispatch_WebhookActionIsSignedLikeAWebhook(t *testing.T) {
	var sig, sigV2, ts, delivery string
	var body []byte
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		sig, sigV2 = r.Header.Get("X-Evey-Signature"), r.Header.Get("X-Evey-Signature-V2")
		ts, delivery = r.Header.Get("X-Evey-Timestamp"), r.Header.Get("X-Evey-Delivery")
		body, _ = io.ReadAll(r.Body)
	})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionWebhook, URL: "http://public.test/hook", Secret: "hmac-secret"})
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib-1"})
	h.svc.Wait()
	mac := hmac.New(sha256.New, []byte("hmac-secret"))
	mac.Write(body)
	if sig != fmt.Sprintf("sha256=%x", mac.Sum(nil)) {
		t.Fatalf("v1 signature %q does not verify", sig)
	}
	mac = hmac.New(sha256.New, []byte("hmac-secret"))
	mac.Write([]byte(ts + "." + delivery + "."))
	mac.Write(body)
	if sigV2 != fmt.Sprintf("sha256=%x", mac.Sum(nil)) {
		t.Fatalf("v2 signature %q does not verify", sigV2)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload["event"] != "library.scan.completed" {
		t.Fatalf("payload %s", body)
	}
}

type scanCompleted struct{ LibraryID string }

func (scanCompleted) EventName() string { return "library.scan.completed" }

func TestSend_RedirectIsNotFollowed(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.9.9.9:8080/elsewhere", http.StatusFound)
	})
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "GET",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	res, err := h.svc.Test(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusFound || len(h.dialed) != 1 {
		t.Fatalf("status %d, dialed %v: the redirect was followed", res.StatusCode, h.dialed)
	}
}

func TestSend_ANameThatMovedIsNotSent(t *testing.T) {
	hits := 0
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits++ })
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "GET",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.mu.Lock()
	h.resolve["radarr.lan"] = []net.IP{net.ParseIP("192.168.50.99")}
	h.mu.Unlock()
	res, err := h.svc.Test(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 0 || res.Error != ErrAddressMoved.Error() {
		t.Fatalf("hits %d, result %+v", hits, res)
	}
}

func TestSend_KeyInQueryReplacesATemplateParameterAndNeverShowsInErrors(t *testing.T) {
	var query url.Values
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) { query = r.URL.Query() })
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "GET",
		URL: "http://public.test/x?apikey=forged&t={{event}}", InjectMode: "query", InjectName: "apikey", Secret: "the-real-key"})
	if _, err := h.svc.Test(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	if query.Get("apikey") != "the-real-key" || len(query["apikey"]) != 1 || query.Get("t") != automation.TestEvent {
		t.Fatalf("query %v", query)
	}
	if msg := sendError(&url.Error{Op: "Get", URL: "http://x/?apikey=the-real-key", Err: errors.New("dial the-real-key")}, "the-real-key").Error(); msg != "connection failed: dial [redacted]" {
		t.Fatalf("error %q", msg)
	}
}

// The real LAN client, as wired in production, never connects anywhere but
// the pinned address, and never to an always-refused one.
func TestRealLANClient_RefusesLoopbackAndOtherAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	p, _ := strconv.Atoi(port)
	c := ssrf.NewLanHTTPClient(ssrf.LanOptions{IP: net.ParseIP("127.0.0.1"), Port: p, Timeout: 2 * time.Second})
	if _, err := c.Get(srv.URL); !errors.Is(err, ssrf.ErrLanRefused) {
		t.Fatalf("loopback: err = %v, want ErrLanRefused", err)
	}
	c = ssrf.NewLanHTTPClient(ssrf.LanOptions{IP: net.ParseIP("192.0.2.1"), Port: p, Timeout: 2 * time.Second})
	if _, err := c.Get("http://127.0.0.1:" + strconv.Itoa(p+1) + "/"); !errors.Is(err, ssrf.ErrLanRefused) {
		t.Fatalf("other port: err = %v, want ErrLanRefused", err)
	}
}

func TestDemo_LocksEverything(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.svc.demo = true
	if _, err := h.svc.Save(context.Background(), SaveInput{}); !errors.Is(err, ErrDemo) {
		t.Fatalf("save: %v", err)
	}
	if _, err := h.svc.Probe(context.Background(), "http://radarr.lan"); !errors.Is(err, ErrDemo) {
		t.Fatalf("probe: %v", err)
	}
	if _, err := h.svc.Test(context.Background(), "x"); !errors.Is(err, ErrDemo) {
		t.Fatalf("test: %v", err)
	}
}

func TestDispatch_OnlyTheApprovedTriggerWritesOnTheRequest(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	addRequest(h, mediarequest.MediaTypeMovie)
	h.save(t, SaveInput{Trigger: "media.request.available", Action: automation.ActionWebhook, URL: "http://public.test/hook", Secret: "s"})
	h.svc.handleEvent(context.Background(), mediarequest.RequestAvailable{RequestID: "req-1"})
	h.svc.Wait()
	if len(h.repo.sent) != 1 {
		t.Fatalf("sent %d, want 1", len(h.repo.sent))
	}
	if o, ok := h.requests.outcomes["req-1"]; ok {
		t.Fatalf("a notification overwrote the request's outcome: %+v", o)
	}
}

func TestPlace_ASingleLabelNameIsDynamicOnlyInsideTheServersNetworks(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.svc.dockerDNS = func() bool { return true }
	h.resolve["sonarr"] = []net.IP{net.ParseIP("172.30.0.21")}
	h.resolve["evil"] = []net.IP{net.ParseIP("192.168.50.31")}
	h.resolve["inside"] = []net.IP{net.ParseIP("172.30.0.31")}
	h.svc.reverse = func(_ context.Context, addr string) ([]string, error) {
		return map[string][]string{"172.30.0.5": {"evey.lan-net."}, "172.30.0.21": {"sonarr.lan-net."}, "172.30.0.31": {"victim.lan-net."},
			"172.30.0.41": {"forged.home."}}[addr], nil
	}
	// Docker forwards upstream the reverse lookups it does not know: an answer
	// carrying the name without the server's own network name is no container.
	h.resolve["forged"] = []net.IP{net.ParseIP("172.30.0.41")}
	if p, err := h.svc.place(context.Background(), "forged"); err != nil || p.Dynamic {
		t.Fatalf("a reverse answer from upstream: %+v %v, want pinned", p, err)
	}
	if p, err := h.svc.place(context.Background(), "inside"); err != nil || p.Dynamic {
		t.Fatalf("an upstream name inside the network: %+v %v, want pinned", p, err)
	}
	h.resolve["bcast"] = []net.IP{net.ParseIP("172.30.255.255")}
	p, err := h.svc.place(context.Background(), "sonarr")
	if err != nil || !p.Dynamic {
		t.Fatalf("container name: %+v %v, want dynamic", p, err)
	}
	p, err = h.svc.place(context.Background(), "evil")
	if err != nil || p.Dynamic || p.Network != automation.NetworkLAN {
		t.Fatalf("name forwarded upstream: %+v %v, want pinned", p, err)
	}
	if _, err := h.svc.Save(context.Background(), SaveInput{Name: "x", Trigger: "media.item.added", Action: automation.ActionWebhook,
		URL: "http://evil:8080/", Secret: "s"}); !errors.Is(err, ErrIPChanged) {
		t.Fatalf("unconfirmed upstream name saved: %v", err)
	}
	if _, err := h.svc.place(context.Background(), "bcast"); !errors.Is(err, ErrAddressRefused) {
		t.Fatalf("broadcast: %v", err)
	}
}

func TestSend_AResolverOutageIsRetriedNotTakenForAMove(t *testing.T) {
	hits := 0
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits++ })
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "GET",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.svc.retryDelays = []time.Duration{10 * time.Millisecond}
	calls := 0
	h.svc.resolve = func(context.Context, string) ([]net.IP, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("server misbehaving")
		}
		return []net.IP{lanIP}, nil
	}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	if hits != 1 || h.repo.sent[len(h.repo.sent)-1].StatusCode != 200 {
		t.Fatalf("hits %d, history %+v", hits, h.repo.sent[len(h.repo.sent)-1])
	}
}

func TestVariables_AProviderIDThatIsNoNumberIsLeftOut(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	v := h.svc.variables(context.Background(), &eventFacts{name: "x", request: &mediarequest.Request{ID: "r", Provider: "tmdb", ProviderID: "{}", MediaType: mediarequest.MediaTypeMovie}})
	if _, ok := v["tmdb_id"]; ok {
		t.Fatalf("tmdb_id %q kept", v["tmdb_id"].Text)
	}
	if _, err := automation.RenderBody(`{"tmdbId":{{tmdb_id}}}`, v, true, false); !errors.Is(err, automation.ErrBodyNotJSON) {
		t.Fatalf("body with a missing id sent: %v", err)
	}
}

// The Docker gateway is the host the server runs on: a tool in the host's
// network is reached there, so it is a local destination, pinned and
// confirmed like any address.
func TestPlace_TheDockerGatewayIsALocalDestination(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	p, err := h.svc.place(context.Background(), "172.30.0.1")
	if err != nil || p.Network != automation.NetworkLAN || p.Dynamic || p.IP.String() != "172.30.0.1" {
		t.Fatalf("gateway: %+v %v", p, err)
	}
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://172.30.0.1:8123/api/webhook/x", ConfirmedIP: "172.30.0.1"})
	if a.PinnedIP != "172.30.0.1" {
		t.Fatalf("stored %+v", a)
	}
}

// A preview is the request as text: the sample values in the body and the
// path, the key replaced by a placeholder wherever it would go, and no
// address resolved or connected to.
func TestPreview_RendersTheRequestWithoutSendingOrShowingTheKey(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { t.Error("a preview reached the tool") })
	ctx := context.Background()

	res, err := h.svc.Preview(ctx, SaveInput{Trigger: automation.TriggerRequestApproved, Action: automation.ActionHTTP,
		Method: "post", URL: "http://not-resolved.lan:7878/api/v3/movie?src={{media_type}}",
		Headers:      map[string]string{"Content-Type": "application/json"},
		BodyTemplate: `{"title":{{title}},"tmdbId":{{tmdb_id}}}`,
		InjectMode:   "header", InjectName: "X-Api-Key", Secret: "radarr-key-123"})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if res.Method != "POST" || res.URL != "http://not-resolved.lan:7878/api/v3/movie?src=movie" || res.Error != "" {
		t.Errorf("request line %s %s (%s)", res.Method, res.URL, res.Error)
	}
	if res.Body != `{"title":"Evey test","tmdbId":0}` {
		t.Errorf("body %s", res.Body)
	}
	hdr := map[string]string{}
	for _, x := range res.Headers {
		hdr[x.Name] = x.Value
	}
	if hdr["X-Api-Key"] != PreviewSecret || hdr["Content-Type"] != "application/json" {
		t.Errorf("headers %v", hdr)
	}
	if strings.Contains(fmt.Sprint(res), "radarr-key-123") {
		t.Error("the preview shows the key")
	}

	res, err = h.svc.Preview(ctx, SaveInput{Trigger: automation.TriggerRequestApproved, Action: automation.ActionHTTP,
		Method: "GET", URL: "http://not-resolved.lan:7878/hook", InjectMode: "query", InjectName: "apikey"})
	if err != nil || res.URL != "http://not-resolved.lan:7878/hook?apikey="+PreviewSecret {
		t.Errorf("key in the query: %v, %+v", err, res)
	}

	// A body that is not JSON once filled in is said, not sent.
	res, err = h.svc.Preview(ctx, SaveInput{Trigger: automation.TriggerRequestApproved, Action: automation.ActionHTTP,
		Method: "POST", URL: "http://not-resolved.lan:7878/hook", BodyTemplate: `{"title": {{title}}`})
	if err != nil || res.Error == "" {
		t.Errorf("an invalid body: %v, %+v", err, res)
	}

	// The webhook action shows its signature headers without a value computed from a fake key.
	res, err = h.svc.Preview(ctx, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionWebhook, URL: "https://public.test/hook"})
	if err != nil {
		t.Fatalf("Preview webhook: %v", err)
	}
	for _, x := range res.Headers {
		if strings.HasPrefix(x.Name, "X-Evey-") && x.Value != "(set when sent)" {
			t.Errorf("header %s shows %q", x.Name, x.Value)
		}
	}
	if !strings.Contains(res.Body, `"event"`) {
		t.Errorf("webhook body %s", res.Body)
	}

	if _, err = h.svc.Preview(ctx, SaveInput{Trigger: "nope", Action: automation.ActionHTTP, Method: "GET", URL: "http://a.lan/"}); !errors.Is(err, ErrInvalidTrigger) {
		t.Errorf("an unknown trigger: %v", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.dialed) != 0 {
		t.Errorf("a preview connected to %v", h.dialed)
	}
}

// A requester chooses the title, so a title that is a dot segment must not
// climb out of the path the administrator wrote: the filled path is refused,
// while a title that merely contains dots goes through.
func TestBuild_ADotSegmentTitleIsRefused(t *testing.T) {
	for _, title := range []string{"..", "."} {
		path := automation.RenderPath("/api/{{title}}/movie", automation.Vars{"title": {Text: title}})
		if checkPath(path) == nil {
			t.Errorf("title %q gave the accepted path %q", title, path)
		}
	}
	for _, title := range []string{"a..b", "...", "Mr. Robot"} {
		path := automation.RenderPath("/api/{{title}}/movie", automation.Vars{"title": {Text: title}})
		if checkPath(path) != nil {
			t.Errorf("title %q refused (%q)", title, path)
		}
	}
	if checkPath("/api/../admin") == nil || checkPath("/api/./x?a=..") == nil {
		t.Error("a template with a dot segment is accepted")
	}
	if checkPath("/api/x?a=..") != nil {
		t.Error("dots in the query are not a path segment")
	}
}

func TestVariables_MusicRequestCarriesItsMusicBrainzID(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	const mbid = "f5093c06-23e3-404f-aeaa-40f72885ee3a"
	v := h.svc.variables(context.Background(), &eventFacts{name: "x", request: &mediarequest.Request{
		ID: "r", Provider: "musicbrainz", ProviderID: mbid, MediaType: mediarequest.MediaTypeMusic, Title: "Album"}})
	if v["musicbrainz_id"].Text != mbid || v["media_type"].Text != "music" {
		t.Fatalf("vars %+v", v)
	}
	for _, k := range []string{"tmdb_id", "tvdb_id", "imdb_id"} {
		if _, ok := v[k]; ok {
			t.Fatalf("%s set on a music request", k)
		}
	}
	body, err := automation.RenderBody(`{"foreignAlbumId":"{{musicbrainz_id}}","title":"{{title}}"}`, v, true, false)
	if err != nil || body != `{"foreignAlbumId":"`+mbid+`","title":"Album"}` {
		t.Fatalf("body %q, %v", body, err)
	}
}

func TestVariables_AMalformedMusicBrainzIDIsLeftOut(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	v := h.svc.variables(context.Background(), &eventFacts{name: "x", request: &mediarequest.Request{
		ID: "r", Provider: "musicbrainz", ProviderID: `x","evil":"`, MediaType: mediarequest.MediaTypeMusic}})
	if _, ok := v["musicbrainz_id"]; ok {
		t.Fatalf("musicbrainz_id %q kept", v["musicbrainz_id"].Text)
	}
}

func TestVariables_MusicBrainzIDIsAKnownVariableOfTheTestEvent(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	if !automation.KnownVariable("musicbrainz_id") {
		t.Fatal("musicbrainz_id refused in a template")
	}
	_, v := h.svc.testFacts(&automation.Automation{Trigger: automation.TriggerRequestApproved})
	if _, ok := v["musicbrainz_id"]; !ok {
		t.Fatal("the test event leaves musicbrainz_id empty")
	}
}

// An album that became available fires the automations on
// media.request.available, filtered on music, with its MusicBrainz id.
func TestDispatch_AvailableAlbumFillsItsMusicBrainzID(t *testing.T) {
	const mbid = "f5093c06-23e3-404f-aeaa-40f72885ee3a"
	var body map[string]any
	h := newHarness(t, func(_ http.ResponseWriter, r *http.Request) { _ = json.NewDecoder(r.Body).Decode(&body) })
	h.requests.reqs["req-1"] = &mediarequest.Request{ID: "req-1", UserID: "usr-1", MediaType: mediarequest.MediaTypeMusic,
		Provider: "musicbrainz", ProviderID: mbid, Title: "Album", Status: mediarequest.StatusAvailable}
	h.save(t, SaveInput{Trigger: "media.request.available", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/api/v1/album", Headers: map[string]string{"Content-Type": "application/json"},
		BodyTemplate: `{"mbid":{{musicbrainz_id}},"type":{{media_type}}}`, ConfirmedIP: "192.168.50.10",
		Filter: automation.Filter{MediaType: "music"}})

	h.svc.handleEvent(context.Background(), mediarequest.RequestAvailable{RequestID: "req-1", MediaType: mediarequest.MediaTypeMusic,
		Provider: "musicbrainz", ProviderID: mbid})
	h.svc.Wait()

	if len(h.repo.sent) != 1 || body["mbid"] != mbid || body["type"] != "music" {
		t.Fatalf("sent %d, body %v", len(h.repo.sent), body)
	}
}

// A music request stored with a film's id fills no tmdb_id: the action never
// adds a film where an album was asked for.
func TestDispatch_StoredMusicRequestWithAFilmIDFillsNoID(t *testing.T) {
	var body map[string]any
	h := newHarness(t, func(_ http.ResponseWriter, r *http.Request) { _ = json.NewDecoder(r.Body).Decode(&body) })
	h.requests.reqs["req-1"] = &mediarequest.Request{ID: "req-1", UserID: "usr-1", MediaType: mediarequest.MediaTypeMusic,
		Provider: "tmdb", ProviderID: "123", Title: "Album", Status: mediarequest.StatusApproved}
	h.save(t, SaveInput{Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/api/v1/album", Headers: map[string]string{"Content-Type": "application/json"},
		BodyTemplate: `{"tmdb":"{{tmdb_id}}","mbid":"{{musicbrainz_id}}"}`, ConfirmedIP: "192.168.50.10",
		Filter: automation.Filter{MediaType: "music"}})

	h.svc.handleEvent(context.Background(), approvedEvent())
	h.svc.Wait()

	if len(h.repo.sent) != 1 || body["tmdb"] != "" || body["mbid"] != "" {
		t.Fatalf("sent %d, body %v", len(h.repo.sent), body)
	}
}
