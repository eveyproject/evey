package pluginrunner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner/pluginjson"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// Ceiling on waiting for the plugin socket to bind. Generous ON PURPOSE:
	// the wait is cut as soon as the process dies (waitForSocket watches
	// procDone), so the ceiling only matters for a process that is alive but
	// slow to start. At 10 s, a node launched during the boot scan + the
	// keyframe backfill and deprioritised (nice 10) expired before its bind,
	// and the plugin was parked in Error although it was running.
	ipcConnectTimeout = 90 * time.Second
	ipcCallTimeout    = 5 * time.Second
	sockPollInterval  = 100 * time.Millisecond
)

type ipcClient struct {
	conn   *grpc.ClientConn
	plugin pluginv1.PluginServiceClient
	// pluginID and usage are set before the client is published.
	pluginID   string
	usage      *plugin.APIUsage
	apiVersion atomic.Value // string: the version GetCapabilities declared
}

// newIPCClient waits for the socket to bind then opens the gRPC connection.
// procDone is the channel closed when the plugin process dies: it stops the
// wait right away instead of burning the ceiling on a vanished process (pass
// nil = no watching, used by tests).
//
// pluginPID is the process that must be listening on the socket (the plugin
// itself, bwrap's sandboxed child under bubblewrap): every connection checks
// it through SO_PEERCRED, the mirror of the host socket's check. The socket
// directories sit in a group the plugins share, so without it a plugin that
// beat another to its plugin.sock would be handed that plugin's events and
// configuration. 0 skips the check (tests that serve the socket in-process).
func newIPCClient(sockPath string, procDone <-chan struct{}, pluginPID int) (*ipcClient, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ipcConnectTimeout)
	defer cancel()

	if err := waitForSocket(ctx, sockPath, procDone, pluginPID); err != nil {
		return nil, fmt.Errorf("wait for plugin socket: %w", err)
	}

	conn, err := grpc.NewClient(
		"unix://"+sockPath,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialPluginSock(ctx, sockPath, pluginPID)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(10*1024*1024),
			grpc.MaxCallSendMsgSize(10*1024*1024),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("dial plugin socket: %w", err)
	}

	return &ipcClient{
		conn:   conn,
		plugin: pluginv1.NewPluginServiceClient(conn),
	}, nil
}

func (c *ipcClient) Initialize(ctx context.Context, pluginID string, config map[string]string, hostVersion string) error {
	callCtx, cancel := context.WithTimeout(ctx, ipcCallTimeout)
	defer cancel()

	resp, err := c.plugin.Initialize(callCtx, &pluginv1.InitRequest{
		PluginId:    pluginID,
		Config:      config,
		HostVersion: hostVersion,
	})
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if !resp.Success {
		return fmt.Errorf("initialize failed: %s", resp.Error)
	}
	return nil
}

func (c *ipcClient) Shutdown(ctx context.Context, reason string) error {
	callCtx, cancel := context.WithTimeout(ctx, ipcCallTimeout)
	defer cancel()
	_, err := c.plugin.Shutdown(callCtx, &pluginv1.ShutdownRequest{Reason: reason})
	return err
}

func (c *ipcClient) OnEvent(ctx context.Context, eventType string, payload map[string]any, source string) error {
	callCtx, cancel := context.WithTimeout(ctx, ipcCallTimeout)
	defer cancel()

	n, err := c.notification(eventType, payload, source, time.Now())
	if err != nil {
		return err
	}
	_, err = c.plugin.OnEvent(callCtx, n)
	return err
}

// Ask is OnEvent with the plugin's answer kept, under its own timeout: a
// metadata lookup goes out to the network and takes longer than a
// notification.
func (c *ipcClient) Ask(ctx context.Context, eventType string, payload map[string]any, source string, timeout time.Duration) (plugin.Answer, error) {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	n, err := c.notification(eventType, payload, source, time.Now())
	if err != nil {
		return plugin.Answer{}, err
	}
	resp, err := c.plugin.OnEvent(callCtx, n)
	if err != nil {
		return plugin.Answer{}, err
	}
	return c.answer(ctx, resp)
}

// notification builds the event as the plugin's API version reads it: a
// version 2 plugin gets payload_json and occurred_at only, any other both
// those and the deprecated Struct payload and Timestamp.
func (c *ipcClient) notification(eventType string, payload map[string]any, source string, at time.Time) (*pluginv1.EventNotification, error) {
	js, err := pluginjson.EncodeObject(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal event payload: %w", err)
	}
	n := &pluginv1.EventNotification{
		EventType:   eventType,
		Source:      source,
		PayloadJson: js,
		OccurredAt:  pluginjson.OccurredAt(at),
	}
	if c.getAPIVersion() == plugin.APIVersionCurrent {
		return n, nil
	}
	pbPayload, err := structpb.NewStruct(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal event payload: %w", err)
	}
	n.Payload = pbPayload             //nolint:staticcheck // api_version 1 plugins read the Struct payload
	n.Timestamp = timestamppb.New(at) //nolint:staticcheck // api_version 1 plugins read the Timestamp
	return n, nil
}

// answer reads a plugin's EventResponse: the typed results as sent, JSON from
// result_json, else from the deprecated Struct result (logged and recorded as
// deprecated API use).
func (c *ipcClient) answer(ctx context.Context, resp *pluginv1.EventResponse) (plugin.Answer, error) {
	if !resp.GetHandled() {
		return plugin.Answer{}, nil
	}
	a := plugin.Answer{Handled: true}
	if m := resp.GetMetadata(); m != nil {
		a.Metadata = &plugin.MetadataAnswer{}
		for _, t := range m.GetTexts() {
			a.Metadata.Texts = append(a.Metadata.Texts, plugin.MetadataText{
				Locale: t.GetLocale(), Title: t.GetTitle(), Overview: t.GetOverview(), Tagline: t.GetTagline(),
			})
		}
	}
	if u := resp.GetHistoryUsers(); u != nil {
		a.HistoryUsers = &plugin.HistoryUsersAnswer{Error: u.GetError()}
		for _, hu := range u.GetUsers() {
			a.HistoryUsers.Users = append(a.HistoryUsers.Users, plugin.HistoryUser{ID: hu.GetId(), Name: hu.GetName()})
		}
	}
	if e := resp.GetHistoryExport(); e != nil {
		a.HistoryExport = &plugin.HistoryExportAnswer{Sent: int(e.GetSent()), Error: e.GetError()}
	}
	js, err := pluginjson.DecodeObject("result_json", resp.GetResultJson())
	if err != nil {
		return plugin.Answer{}, fmt.Errorf("plugin %s: %w", c.pluginID, err)
	}
	a.JSON = js
	legacy := resp.Result //nolint:staticcheck // api_version 1 answers
	if legacy == nil {
		return a, nil
	}
	c.usage.MarkDeprecated(c.pluginID)
	if paths := pluginjson.KindlessPaths(legacy); len(paths) > 0 {
		slog.WarnContext(ctx, "plugin answer carries a Struct value with no kind set, read as null",
			slog.String("plugin", c.pluginID), slog.String("field", "result"), slog.Any("paths", paths))
	}
	if a.JSON == nil {
		a.JSON = legacy.AsMap()
		a.LegacyStruct = true
	}
	return a, nil
}

func (c *ipcClient) setAPIVersion(v string) { c.apiVersion.Store(v) }

func (c *ipcClient) getAPIVersion() string {
	v, _ := c.apiVersion.Load().(string)
	return v
}

// GetCapabilities asks the plugin for the API version it speaks. A plugin
// that does not serve the RPC is on version 1.
func (c *ipcClient) GetCapabilities(ctx context.Context) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, ipcCallTimeout)
	defer cancel()
	resp, err := c.plugin.GetCapabilities(callCtx, &pluginv1.GetCapabilitiesRequest{})
	if status.Code(err) == codes.Unimplemented {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(resp.GetApiVersion()), nil
}

func (c *ipcClient) HealthCheck(ctx context.Context) (bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, ipcCallTimeout)
	defer cancel()

	resp, err := c.plugin.HealthCheck(callCtx, &pluginv1.HealthCheckRequest{})
	if err != nil {
		return false, err
	}
	return resp.Healthy, nil
}

func (c *ipcClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

// waitForSocket probes the socket until a dial succeeds. Two failure exits,
// not to be confused on the admin side: the process died before binding (the
// real cause, its exit code and stdout are usable), or it is still alive and
// did not bind within the ceiling (much rarer since the ceiling is wide - see
// ipcConnectTimeout).
func waitForSocket(ctx context.Context, sockPath string, procDone <-chan struct{}, pluginPID int) error {
	dir := filepath.Dir(sockPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create socket dir: %w", err)
	}

	ticker := time.NewTicker(sockPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for socket %s", sockPath)
		case <-procDone:
			// One last try: the process may have bound then given up the ghost
			// between two ticks, in which case the socket is usable.
			if conn, err := dialPluginSockTimeout(sockPath, pluginPID); err == nil {
				conn.Close()
				return nil
			} else if errors.Is(err, errSockImpostor) {
				return err
			}
			return fmt.Errorf("plugin process exited before binding %s", sockPath)
		case <-ticker.C:
			// Try to actually dial, not just check file existence
			conn, err := dialPluginSockTimeout(sockPath, pluginPID)
			if err == nil {
				conn.Close()
				return nil
			}
			if errors.Is(err, errSockImpostor) {
				return err // another process holds the plugin's socket: no retry
			}
		}
	}
}

// errSockImpostor: the plugin socket is served by a process other than the
// plugin.
var errSockImpostor = errors.New("plugin socket served by another process")

func dialPluginSockTimeout(sockPath string, pluginPID int) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sockPollInterval)
	defer cancel()
	return dialPluginSock(ctx, sockPath, pluginPID)
}

// dialPluginSock connects to the plugin socket and refuses it unless pluginPID
// is the listener (0 skips the check).
func dialPluginSock(ctx context.Context, sockPath string, pluginPID int) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", sockPath)
	if err != nil || pluginPID <= 0 {
		return conn, err
	}
	pid, err := sockListenerPID(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("plugin socket peer: %w", err)
	}
	if pid != pluginPID {
		conn.Close()
		return nil, fmt.Errorf("%w: pid %d, want %d", errSockImpostor, pid, pluginPID)
	}
	return conn, nil
}
