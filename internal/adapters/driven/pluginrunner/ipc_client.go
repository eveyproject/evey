package pluginrunner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/pluginhost/compat"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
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
	pluginID string
	usage    *plugin.APIUsage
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

	n, err := compat.Notification(c.pluginID, eventType, source, payload, time.Now())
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

	n, err := compat.Notification(c.pluginID, eventType, source, payload, time.Now())
	if err != nil {
		return plugin.Answer{}, fmt.Errorf("%w: %w", plugin.ErrNotDelivered, err)
	}
	resp, err := c.plugin.OnEvent(callCtx, n)
	if err != nil {
		return plugin.Answer{}, err
	}
	return compat.Answer(ctx, c.usage, c.pluginID, resp)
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
