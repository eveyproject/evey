package grpcapi

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
)

// WRITER -> READER round trip. The existing GetPluginLogs tests built a
// "<id>.log" in JSON themselves, i.e. the format the reader imagined - nobody
// had checked against what PluginLogger really writes ("<id>-YYYY-MM-DD.log",
// raw stdout lines). As a result, the admin panel's plugin log viewer always
// returned total=0, and during the weather-v2 incident the admin had NO
// detail beyond the generic "timeout waiting for socket" - while the plugin's
// stdout held enough to decide.
func TestGetPluginLogsReadsWhatPluginLoggerActuallyWrites(t *testing.T) {
	logRoot := t.TempDir()

	// The writer, as it runs in prod: NewPluginLogger already receives the
	// "plugins" subfolder (see wire_infra.go).
	logger := pluginrunner.NewPluginLogger(logRoot+"/plugins", 30)
	logger.WriteLog("plg-abc", "[INFO] plugin process started pid=4242")
	// The plugin's raw stdout/stderr goes through Writer(): no timestamp, no JSON.
	if _, err := logger.Writer("plg-abc").Write([]byte("weather-v2 listening on /tmp/evey/plugins/plg-abc/plugin.sock\n")); err != nil {
		t.Fatalf("write plugin stdout: %v", err)
	}
	logger.Close()

	d := newTestPluginHandler()
	d.logDir = logRoot

	resp, err := d.GetPluginLogs(context.Background(), &eveyv1.GetPluginLogsRequest{PluginId: "plg-abc"})
	if err != nil {
		t.Fatalf("GetPluginLogs: %v", err)
	}
	if len(resp.Entries) != 2 {
		t.Fatalf("expected 2 entries read from the really written file, got %d (total=%d)", len(resp.Entries), resp.Total)
	}

	if resp.Entries[0].Level != "INFO" {
		t.Errorf("the level must be extracted from the [INFO] prefix, got %q", resp.Entries[0].Level)
	}
	if resp.Entries[0].Message != "plugin process started pid=4242" {
		t.Errorf("message inattendu: %q", resp.Entries[0].Message)
	}
	if resp.Entries[0].Timestamp == nil {
		t.Error("the leading RFC3339 timestamp must be parsed")
	}
	// An unstructured stdout line must stay readable as is rather than be
	// silently dropped.
	if resp.Entries[1].Message != "weather-v2 listening on /tmp/evey/plugins/plg-abc/plugin.sock" {
		t.Errorf("the plugin's raw stdout must be kept, got %q", resp.Entries[1].Message)
	}
}

// The pluginID is only validated against separators and "..": a glob pattern
// must still not sweep up the other plugins' logs.
func TestGetPluginLogsIgnoresGlobMetacharactersInPluginID(t *testing.T) {
	logRoot := t.TempDir()
	logger := pluginrunner.NewPluginLogger(logRoot+"/plugins", 30)
	logger.WriteLog("plg-aaa", "[INFO] secret of plugin A")
	logger.WriteLog("plg-bbb", "[INFO] secret of plugin B")
	logger.Close()

	d := newTestPluginHandler()
	d.logDir = logRoot

	resp, err := d.GetPluginLogs(context.Background(), &eveyv1.GetPluginLogsRequest{PluginId: "plg-*"})
	if err != nil {
		t.Fatalf("GetPluginLogs: %v", err)
	}
	if len(resp.Entries) != 0 {
		t.Errorf("a pluginID with metacharacters must return nothing, got %d entries", len(resp.Entries))
	}
}

// The admin panel asks for limit=100 WITHOUT an offset: it must get the end of
// the log, not its start. With multi-day files concatenated, serving the
// first 100 lines amounts to showing logs from before the failure being
// investigated.
func TestGetPluginLogsWithoutOffsetServesTheTail(t *testing.T) {
	logRoot := t.TempDir()
	logger := pluginrunner.NewPluginLogger(logRoot+"/plugins", 30)
	for i := range 10 {
		logger.WriteLog("plg-tail", "[INFO] line "+strconv.Itoa(i))
	}
	logger.Close()

	d := newTestPluginHandler()
	d.logDir = logRoot

	resp, err := d.GetPluginLogs(context.Background(), &eveyv1.GetPluginLogsRequest{PluginId: "plg-tail", Limit: 3})
	if err != nil {
		t.Fatalf("GetPluginLogs: %v", err)
	}
	if resp.Total != 10 {
		t.Errorf("total must stay the full count, got %d", resp.Total)
	}
	if len(resp.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(resp.Entries))
	}
	if resp.Entries[0].Message != "line 7" || resp.Entries[2].Message != "line 9" {
		t.Errorf("expected lines 7..9 (the end), got %q..%q",
			resp.Entries[0].Message, resp.Entries[2].Message)
	}
}

// The line the front-end budget report route writes (WriteLog prepends the
// timestamp) must come out of the admin reader as a WARN entry.
func TestParsePluginLogLine_ClientBudgetReport(t *testing.T) {
	line := time.Now().UTC().Format(time.RFC3339) + " [WARN] client budget: surface=tv slot=home.top version=1.1.0 state=throttled fps=50 budget=6 script=3% budgetScript=10% action=steps window=5s user=user-1"
	e := parsePluginLogLine(line)
	if e.Level != "WARN" {
		t.Fatalf("level = %q, want WARN", e.Level)
	}
	if !strings.HasPrefix(e.Message, "client budget: surface=tv slot=home.top") || e.Timestamp == nil {
		t.Fatalf("unexpected entry: %+v", e)
	}
}
