package pluginrunner

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/structpb"
)

// fakePluginServer plays a plugin over a real unix socket.
type fakePluginServer struct {
	pluginv1.UnimplementedPluginServiceServer
	apiVersion string // what GetCapabilities would answer; the host never asks
	reply      *pluginv1.EventResponse

	mu          sync.Mutex
	received    []*pluginv1.EventNotification
	initialized bool
	capsCalls   int
}

func (s *fakePluginServer) GetCapabilities(context.Context, *pluginv1.GetCapabilitiesRequest) (*pluginv1.GetCapabilitiesResponse, error) {
	s.mu.Lock()
	s.capsCalls++
	s.mu.Unlock()
	return &pluginv1.GetCapabilitiesResponse{ApiVersion: s.apiVersion}, nil
}

func (s *fakePluginServer) Initialize(context.Context, *pluginv1.InitRequest) (*pluginv1.InitResponse, error) {
	s.mu.Lock()
	s.initialized = true
	s.mu.Unlock()
	return &pluginv1.InitResponse{Success: true}, nil
}

func (s *fakePluginServer) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (s *fakePluginServer) OnEvent(_ context.Context, n *pluginv1.EventNotification) (*pluginv1.EventResponse, error) {
	s.mu.Lock()
	s.received = append(s.received, n)
	s.mu.Unlock()
	if s.reply == nil {
		return &pluginv1.EventResponse{}, nil
	}
	return s.reply, nil
}

func (s *fakePluginServer) initDone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initialized
}

func (s *fakePluginServer) last(t *testing.T) *pluginv1.EventNotification {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.received) == 0 {
		t.Fatal("the plugin received nothing")
	}
	return s.received[len(s.received)-1]
}

// serveFakePlugin serves srv on a socket and returns its path.
func serveFakePlugin(t *testing.T, srv *fakePluginServer) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "evey-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "plugin.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	g := grpc.NewServer()
	pluginv1.RegisterPluginServiceServer(g, srv)
	go func() { _ = g.Serve(l) }()
	t.Cleanup(func() { g.Stop(); _ = os.RemoveAll(dir) })
	return sock
}

// fakeClient connects to srv as the runner does.
func fakeClient(t *testing.T, srv *fakePluginServer, usage *plugin.APIUsage) *ipcClient {
	t.Helper()
	c, err := newIPCClient(serveFakePlugin(t, srv), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	c.pluginID = "plg"
	c.usage = usage
	return c
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func checkOccurredAt(t *testing.T, n *pluginv1.EventNotification) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, n.GetOccurredAt())
	if err != nil || !strings.HasSuffix(n.GetOccurredAt(), "Z") || time.Since(at) > time.Minute {
		t.Fatalf("occurred_at %q: %v", n.GetOccurredAt(), err)
	}
}

// Every plugin gets both forms of an event, whatever version it declares:
// payload_json and occurred_at, and the deprecated Struct payload and
// Timestamp. Receiving them is no deprecated use.
func TestNotification_EveryPluginGetsBothForms(t *testing.T) {
	for _, v := range []string{"", "1", "1.0.0", "2"} {
		t.Run("api_version "+v, func(t *testing.T) {
			srv := &fakePluginServer{apiVersion: v}
			usage := plugin.NewAPIUsage()
			c := fakeClient(t, srv, usage)
			if _, err := c.Ask(context.Background(), "metadata.request", map[string]any{"title": "Heat", "n": 2}, "host", time.Second); err != nil {
				t.Fatal(err)
			}
			n := srv.last(t)
			if n.GetPayloadJson() != `{"n":2,"title":"Heat"}` {
				t.Errorf("payload_json %q", n.GetPayloadJson())
			}
			checkOccurredAt(t, n)
			if n.GetPayload().AsMap()["title"] != "Heat" || n.GetTimestamp() == nil { //nolint:staticcheck // the deprecated form is still sent
				t.Error("the Struct payload and the Timestamp are still sent")
			}
			if !n.GetTimestamp().AsTime().Truncate(time.Second).Equal(mustRFC3339(t, n.GetOccurredAt())) { //nolint:staticcheck // both forms carry the same date
				t.Errorf("timestamp %v vs occurred_at %s", n.GetTimestamp().AsTime(), n.GetOccurredAt()) //nolint:staticcheck // idem
			}
			if f := usage.Fields("plg"); len(f) != 0 {
				t.Errorf("receiving both forms is no deprecated use: %v", f)
			}
		})
	}
	srv := &fakePluginServer{}
	if err := fakeClient(t, srv, plugin.NewAPIUsage()).OnEvent(context.Background(), "media.added", nil, "host"); err != nil {
		t.Fatal(err)
	}
	if n := srv.last(t); n.GetPayloadJson() != "{}" || n.GetPayload() == nil { //nolint:staticcheck // deprecated form of an empty payload
		t.Errorf("empty payload: %q %v", n.GetPayloadJson(), n.GetPayload()) //nolint:staticcheck // idem
	}
}

func mustRFC3339(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// A payload the Struct cannot hold still reaches the plugin as JSON.
func TestNotification_PayloadWithoutStructForm(t *testing.T) {
	srv := &fakePluginServer{}
	if err := fakeClient(t, srv, plugin.NewAPIUsage()).OnEvent(context.Background(), "x", map[string]any{"ids": []string{"a", "b"}}, "host"); err != nil {
		t.Fatal(err)
	}
	if n := srv.last(t); n.GetPayloadJson() != `{"ids":["a","b"]}` {
		t.Errorf("payload_json %q", n.GetPayloadJson())
	}
}

func TestAsk_TypedAnswers(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{
		Handled:       true,
		Metadata:      &pluginv1.MetadataResult{Texts: []*pluginv1.MetadataText{{Locale: "fr", Title: "Heat", Overview: "o", Tagline: "t"}}},
		HistoryUsers:  &pluginv1.HistoryUsersResult{Users: []*pluginv1.HistoryUser{{Id: "u1", Name: "Ann"}}, Error: "partial"},
		HistoryExport: &pluginv1.HistoryExportResult{Sent: 12, Error: "stopped"},
	}}
	usage := plugin.NewAPIUsage()
	a, err := fakeClient(t, srv, usage).Ask(context.Background(), "metadata.request", nil, "host", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Handled || a.JSON != nil || a.LegacyStruct {
		t.Fatalf("answer %+v", a)
	}
	if got := a.Metadata.Texts; len(got) != 1 || got[0] != (plugin.MetadataText{Locale: "fr", Title: "Heat", Overview: "o", Tagline: "t"}) {
		t.Errorf("metadata %+v", got)
	}
	if a.HistoryUsers.Error != "partial" || len(a.HistoryUsers.Users) != 1 || !reflect.DeepEqual(a.HistoryUsers.Users[0], plugin.HistoryUser{ID: "u1", Name: "Ann"}) {
		t.Errorf("history users %+v", a.HistoryUsers)
	}
	if *a.HistoryExport != (plugin.HistoryExportAnswer{Sent: 12, Error: "stopped"}) {
		t.Errorf("history export %+v", a.HistoryExport)
	}
	if f := usage.Fields("plg"); len(f) != 0 {
		t.Errorf("typed answers are no deprecated use: %v", f)
	}
}

func TestAsk_ResultJSON(t *testing.T) {
	legacy, _ := structpb.NewStruct(map[string]any{"from": "struct"})
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: true, ResultJson: `{"from":"json","n":1}`, Result: legacy}} //nolint:staticcheck // the deprecated answer under test
	usage := plugin.NewAPIUsage()
	a, err := fakeClient(t, srv, usage).Ask(context.Background(), "custom", nil, "host", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if a.JSON["from"] != "json" || a.JSON["n"] != float64(1) || a.LegacyStruct {
		t.Errorf("result_json comes before the Struct: %+v", a)
	}
	if f := usage.Fields("plg"); len(f) != 1 || f[0] != plugin.FieldEventResponseResult {
		t.Errorf("a Struct result, even unread, is deprecated use: %v", f)
	}
}

func TestAsk_RefusesResultJSONThatIsNotAnObject(t *testing.T) {
	for name, js := range map[string]string{
		"array":     `[{"a":1}]`,
		"malformed": `{"a":`,
		"too big":   `{"a":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: true, ResultJson: js}}
			_, err := fakeClient(t, srv, plugin.NewAPIUsage()).Ask(context.Background(), "custom", nil, "host", 5*time.Second)
			if err == nil || !strings.Contains(err.Error(), "plugin plg") || !strings.Contains(err.Error(), "result_json") {
				t.Fatalf("err %v, want one naming the plugin and result_json", err)
			}
		})
	}
}

// The Struct result is still read when nothing else is sent. It logs one WARN
// naming the plugin, the field and its replacement (once per start), one for
// a value with no kind, and marks the plugin deprecated.
func TestAsk_StructFallbackWarnsAndMarksDeprecated(t *testing.T) {
	logs := captureSlog(t)
	legacy, _ := structpb.NewStruct(map[string]any{"sent": 3})
	legacy.Fields["error"] = &structpb.Value{}
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: true, Result: legacy}} //nolint:staticcheck // the deprecated answer under test
	usage := plugin.NewAPIUsage()
	a, err := fakeClient(t, srv, usage).Ask(context.Background(), "history.export", nil, "host", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !a.LegacyStruct || a.JSON["sent"] != float64(3) {
		t.Errorf("answer %+v", a)
	}
	if f := usage.Fields("plg"); len(f) != 1 || f[0] != plugin.FieldEventResponseResult {
		t.Errorf("deprecated fields %v", f)
	}
	out := logs.String()
	if !strings.Contains(out, `level=WARN msg="plugin uses a deprecated plugin API field" plugin=plg field=EventResponse.result use_instead="a typed result`) {
		t.Errorf("no WARN naming the plugin, the field and its replacement: %s", out)
	}
	if !strings.Contains(out, `msg="plugin sent a Struct value with no kind set, read as null" plugin=plg field=EventResponse.result paths=[error]`) {
		t.Errorf("no WARN for the value with no kind: %s", out)
	}
	if _, err := fakeClient(t, srv, usage).Ask(context.Background(), "history.export", nil, "host", time.Second); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logs.String(), "plugin uses a deprecated plugin API field"); n != 1 {
		t.Errorf("the deprecated-field WARN is logged once per start, got %d", n)
	}
}

// A plugin that answers only with the current fields logs no WARN.
func TestAsk_CurrentFieldsNoWarn(t *testing.T) {
	logs := captureSlog(t)
	srv := &fakePluginServer{reply: &pluginv1.EventResponse{Handled: true, ResultJson: `{"a":1}`, HistoryExport: &pluginv1.HistoryExportResult{Sent: 1}}}
	usage := plugin.NewAPIUsage()
	if _, err := fakeClient(t, srv, usage).Ask(context.Background(), "history.export", nil, "host", time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "level=WARN") || len(usage.Fields("plg")) != 0 {
		t.Errorf("no WARN and no record expected: %s %v", logs.String(), usage.Fields("plg"))
	}
}

func TestAsk_DeclinedAnswer(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: false, ResultJson: "not json"}}
	a, err := fakeClient(t, srv, plugin.NewAPIUsage()).Ask(context.Background(), "custom", nil, "host", time.Second)
	if err != nil || a.Handled {
		t.Fatalf("a declined event is no answer: %+v %v", a, err)
	}
}

// A plugin woken for a request is started, then connected a moment later: the
// request waits for the connection instead of being refused at once.
func TestRunnerAsk_WaitsForAPluginThatIsStillConnecting(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: true, ResultJson: `{"ok":true}`}}
	r := NewRunner()
	entry := &processEntry{
		cmd:        &exec.Cmd{},
		payloadPID: os.Getpid(),
		cancel:     func() {},
		sockPath:   serveFakePlugin(t, srv),
		pluginID:   "plg",
		done:       make(chan struct{}),
		ready:      make(chan struct{}),
	}
	r.mu.Lock()
	r.processes["plg"] = entry
	r.mu.Unlock()
	t.Cleanup(func() { _ = r.Stop(context.Background(), "plg") })

	type result struct {
		a   plugin.Answer
		err error
	}
	asked := make(chan result, 1)
	go func() {
		a, err := r.Ask(context.Background(), "plg", "custom", nil, 5*time.Second)
		asked <- result{a, err}
	}()
	select {
	case got := <-asked:
		t.Fatalf("answered before the plugin was connected: %+v %v", got.a, got.err)
	case <-time.After(100 * time.Millisecond):
	}

	r.connectIPC(context.Background(), entry, &plugin.Plugin{ID: "plg"})
	select {
	case got := <-asked:
		if got.err != nil || !got.a.Handled || got.a.JSON["ok"] != true {
			t.Fatalf("the plugin's answer once connected: %+v %v", got.a, got.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no answer after the plugin connected")
	}
}

// The wait is bounded by the time given to the answer, and by the process:
// one that never connects, or dies first, is an undelivered request.
func TestRunnerAsk_GivesUpOnAPluginThatNeverConnects(t *testing.T) {
	r := NewRunner()
	slow := &processEntry{cmd: &exec.Cmd{}, cancel: func() {}, pluginID: "slow", done: make(chan struct{}), ready: make(chan struct{})}
	dead := &processEntry{cmd: &exec.Cmd{}, cancel: func() {}, pluginID: "dead", done: make(chan struct{}), ready: make(chan struct{})}
	close(dead.done)
	r.mu.Lock()
	r.processes["slow"], r.processes["dead"] = slow, dead
	r.mu.Unlock()
	t.Cleanup(func() {
		r.mu.Lock()
		delete(r.processes, "slow")
		delete(r.processes, "dead")
		r.mu.Unlock()
	})

	began := time.Now()
	if _, err := r.Ask(context.Background(), "slow", "custom", nil, 150*time.Millisecond); !errors.Is(err, plugin.ErrNotDelivered) {
		t.Fatalf("a plugin that never connects is an undelivered request: %v", err)
	}
	if took := time.Since(began); took < 140*time.Millisecond || took > 2*time.Second {
		t.Fatalf("waited %s for a 150ms answer", took)
	}

	began = time.Now()
	if _, err := r.Ask(context.Background(), "dead", "custom", nil, 5*time.Second); !errors.Is(err, plugin.ErrNotDelivered) {
		t.Fatalf("a process that exited is an undelivered request: %v", err)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("waited %s for a process that had already exited", took)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began = time.Now()
	if _, err := r.Ask(ctx, "slow", "custom", nil, 5*time.Second); !errors.Is(err, plugin.ErrNotDelivered) {
		t.Fatalf("a request given up is an undelivered request: %v", err)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("waited %s after the request was given up", took)
	}
}

// connectIPC with a plugin served in-process: the entry's payload pid is this
// test process, the listener.
func runConnectIPC(t *testing.T, r *Runner, srv *fakePluginServer) (running bool, err error) {
	t.Helper()
	sock := serveFakePlugin(t, srv)
	entry := &processEntry{
		cmd:        &exec.Cmd{},
		payloadPID: os.Getpid(),
		cancel:     func() {},
		sockPath:   sock,
		pluginID:   "plg",
		done:       make(chan struct{}),
	}
	r.mu.Lock()
	r.processes["plg"] = entry
	r.mu.Unlock()
	called := false
	r.WithIPCCallback(func(_ string, e error) { err, called = e, true })
	r.connectIPC(context.Background(), entry, &plugin.Plugin{ID: "plg"})
	if !called {
		t.Fatal("onIPCResult not called")
	}
	r.mu.RLock()
	_, running = r.processes["plg"]
	r.mu.RUnlock()
	t.Cleanup(func() {
		if running {
			_ = r.Stop(context.Background(), "plg")
		}
	})
	return running, err
}

// No plugin is refused at start for its API version, and the start does not
// ask it (Initialize only, as before the typed fields).
func TestConnectIPC_NoPluginRefusedForItsAPIVersion(t *testing.T) {
	for _, v := range []string{"", "1", "1.0.0", "2", "99"} {
		t.Run("api_version "+v, func(t *testing.T) {
			srv := &fakePluginServer{apiVersion: v}
			r := NewRunner()
			r.apiUsage.MarkDeprecated("plg", plugin.FieldEmitEventPayload)
			running, err := runConnectIPC(t, r, srv)
			if err != nil || !running || !srv.initDone() {
				t.Fatalf("err %v running %v initialized %v", err, running, srv.initDone())
			}
			if srv.capsCalls != 0 {
				t.Errorf("GetCapabilities called %d times at start", srv.capsCalls)
			}
			if f := r.PluginDeprecatedFields("plg"); len(f) != 0 {
				t.Errorf("a start resets the record of the previous run: %v", f)
			}
		})
	}
}
