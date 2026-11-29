package pluginrunner

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	apiVersion string // "" with noCaps false still answers GetCapabilities
	noCaps     bool   // GetCapabilities left Unimplemented
	reply      *pluginv1.EventResponse

	mu          sync.Mutex
	received    []*pluginv1.EventNotification
	initialized bool
}

func (s *fakePluginServer) GetCapabilities(context.Context, *pluginv1.GetCapabilitiesRequest) (*pluginv1.GetCapabilitiesResponse, error) {
	if s.noCaps {
		return s.UnimplementedPluginServiceServer.GetCapabilities(context.Background(), nil)
	}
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

// fakeClient connects to srv as the runner does, after the version
// negotiation.
func fakeClient(t *testing.T, srv *fakePluginServer, usage *plugin.APIUsage) *ipcClient {
	t.Helper()
	c, err := newIPCClient(serveFakePlugin(t, srv), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	c.pluginID = "plg"
	c.usage = usage
	r := NewRunner()
	r.apiUsage = usage
	if err := r.negotiateAPIVersion(context.Background(), c, "plg"); err != nil {
		t.Fatal(err)
	}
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

// A version 2 plugin gets payload_json and occurred_at only.
func TestNotification_V2PluginGetsJSONOnly(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2"}
	c := fakeClient(t, srv, plugin.NewAPIUsage())
	if err := c.OnEvent(context.Background(), "media.added", map[string]any{"id": "m1", "n": 2}, "host"); err != nil {
		t.Fatal(err)
	}
	n := srv.last(t)
	if n.GetPayloadJson() != `{"id":"m1","n":2}` {
		t.Errorf("payload_json %q", n.GetPayloadJson())
	}
	checkOccurredAt(t, n)
	if n.Payload != nil || n.Timestamp != nil { //nolint:staticcheck // checking the deprecated fields are left out
		t.Error("a version 2 plugin must not get the Struct payload or the Timestamp")
	}
	if _, err := c.Ask(context.Background(), "history.users", nil, "host", time.Second); err != nil {
		t.Fatal(err)
	}
	if n := srv.last(t); n.GetPayloadJson() != "{}" || n.Payload != nil { //nolint:staticcheck // deprecated field left out
		t.Errorf("empty Ask payload: %q %v", n.GetPayloadJson(), n.Payload) //nolint:staticcheck // idem
	}
}

// A version 1 plugin, or one that does not serve GetCapabilities, gets both
// forms.
func TestNotification_V1PluginGetsBothForms(t *testing.T) {
	for name, srv := range map[string]*fakePluginServer{
		"declared 1": {apiVersion: "1"},
		"no caps":    {noCaps: true},
		"empty":      {apiVersion: ""},
	} {
		t.Run(name, func(t *testing.T) {
			usage := plugin.NewAPIUsage()
			c := fakeClient(t, srv, usage)
			if _, err := c.Ask(context.Background(), "metadata.request", map[string]any{"title": "Heat"}, "host", time.Second); err != nil {
				t.Fatal(err)
			}
			n := srv.last(t)
			if n.GetPayloadJson() != `{"title":"Heat"}` {
				t.Errorf("payload_json %q", n.GetPayloadJson())
			}
			checkOccurredAt(t, n)
			if n.GetPayload().AsMap()["title"] != "Heat" || n.GetTimestamp() == nil { //nolint:staticcheck // the deprecated form is still sent
				t.Error("a version 1 plugin also gets the Struct payload and the Timestamp")
			}
			if _, deprecated := usage.Get("plg"); !deprecated {
				t.Error("a version 1 plugin is on the deprecated API")
			}
		})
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
	if a.HistoryUsers.Error != "partial" || len(a.HistoryUsers.Users) != 1 || a.HistoryUsers.Users[0] != (plugin.HistoryUser{ID: "u1", Name: "Ann"}) {
		t.Errorf("history users %+v", a.HistoryUsers)
	}
	if *a.HistoryExport != (plugin.HistoryExportAnswer{Sent: 12, Error: "stopped"}) {
		t.Errorf("history export %+v", a.HistoryExport)
	}
	if v, deprecated := usage.Get("plg"); v != "2" || deprecated {
		t.Errorf("usage %q %v", v, deprecated)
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
	if _, deprecated := usage.Get("plg"); !deprecated {
		t.Error("a Struct result, even unread, is deprecated API use")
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

// The Struct result is still read when nothing else is sent, logged when a
// value carries no kind, and marks the plugin deprecated.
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
	if _, deprecated := usage.Get("plg"); !deprecated {
		t.Error("deprecated_api not set")
	}
	out := logs.String()
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "plugin=plg") || !strings.Contains(out, "error") {
		t.Errorf("no WARN naming the plugin and the field path: %s", out)
	}
}

func TestAsk_DeclinedAnswer(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2", reply: &pluginv1.EventResponse{Handled: false, ResultJson: "not json"}}
	a, err := fakeClient(t, srv, plugin.NewAPIUsage()).Ask(context.Background(), "custom", nil, "host", time.Second)
	if err != nil || a.Handled {
		t.Fatalf("a declined event is no answer: %+v %v", a, err)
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

func TestConnectIPC_RetiredStructAPIRefusesVersion1(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "1"}
	running, err := runConnectIPC(t, NewRunner().WithStructAPIRetired(true), srv)
	want := "This plugin uses plugin API version 1, which Evey 0.2.0 and later no longer accept: update the plugin."
	if err == nil || err.Error() != want {
		t.Fatalf("err %v, want %q", err, want)
	}
	if running {
		t.Error("a refused plugin is stopped")
	}
	if srv.initDone() {
		t.Error("a refused plugin must not get its configuration")
	}
}

func TestConnectIPC_Version1AcceptedWhenNotRetired(t *testing.T) {
	srv := &fakePluginServer{noCaps: true}
	r := NewRunner().WithStructAPIRetired(false)
	running, err := runConnectIPC(t, r, srv)
	if err != nil || !running || !srv.initDone() {
		t.Fatalf("err %v running %v initialized %v", err, running, srv.initDone())
	}
	if v, deprecated := r.PluginAPIUsage("plg"); v != "" || !deprecated {
		t.Errorf("usage %q %v", v, deprecated)
	}
}

func TestConnectIPC_Version2AcceptedWhenRetired(t *testing.T) {
	srv := &fakePluginServer{apiVersion: "2"}
	r := NewRunner().WithStructAPIRetired(true)
	running, err := runConnectIPC(t, r, srv)
	if err != nil || !running || !srv.initDone() {
		t.Fatalf("err %v running %v initialized %v", err, running, srv.initDone())
	}
	if v, deprecated := r.PluginAPIUsage("plg"); v != "2" || deprecated {
		t.Errorf("usage %q %v", v, deprecated)
	}
}

func TestStructAPIRetirementByServerVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"dev": false, "": false, "unknown": false, "0.1.17": false, "v0.1.99": false,
		"0.2.0-rc.1": false, "0.2.0": true, "v0.2.0": true, "0.2.1": true, "1.0.0": true, "0.10.0": true,
	} {
		if got := NewRunner().WithServerVersion(v).structAPIIsRetired(); got != want {
			t.Errorf("%q: retired %v, want %v", v, got, want)
		}
	}
}
