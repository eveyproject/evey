package pluginrunner

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Prod regression (weather-v2 in ERROR for 3 days): the node plugin had been
// spawned during the boot scan + the keyframe backfill (ffprobe in a loop)
// and with nice 10, so it took more than 10 s to bind its socket. The 10 s
// ceiling expired BEFORE the bind, with no retry, and the plugin was parked
// in ERROR although its process was running fine.
func TestIPCConnectTimeoutLeavesRoomForASlowBoot(t *testing.T) {
	if ipcConnectTimeout < 60*time.Second {
		t.Fatalf("ipcConnectTimeout=%s: too short for a loaded boot (nice 10 + initial scan I/O). "+
			"The wait now stops as soon as the process dies, so a wide ceiling costs nothing.", ipcConnectTimeout)
	}
}

func TestWaitForSocketAbortsAsSoonAsTheProcessExits(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "plugin.sock")
	procDone := make(chan struct{})
	close(procDone) // the process is already dead

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	err := waitForSocket(ctx, sock, procDone, 0)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected: an error when the process died before the bind")
	}
	if !strings.Contains(err.Error(), "exited") {
		t.Errorf("the error must say the process died, not talk about a timeout: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("wait of %s: the process death must cut the wait immediately", elapsed)
	}
}

func TestWaitForSocketKeepsPollingUntilABindLands(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "plugin.sock")
	procDone := make(chan struct{}) // process vivant

	go func() {
		time.Sleep(400 * time.Millisecond)
		l, err := net.Listen("unix", sock)
		if err != nil {
			return
		}
		t.Cleanup(func() { l.Close() })
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := waitForSocket(ctx, sock, procDone, 0); err != nil {
		t.Fatalf("a late but successful bind must be seen: %v", err)
	}
}

// A plugin socket served by any process other than the plugin is refused,
// whoever got to the path first: the socket directories share a group, so a
// neighbour plugin could otherwise sit on it and receive this plugin's events
// and configuration. Here the listener is this test process.
func TestPluginSockRefusesAListenerThatIsNotThePlugin(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "plugin.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, acceptErr := l.Accept()
			if acceptErr != nil {
				return
			}
			c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = waitForSocket(ctx, sock, make(chan struct{}), os.Getppid())
	if !errors.Is(err, errSockImpostor) {
		t.Fatalf("listener is not the plugin: %v, want errSockImpostor", err)
	}
	if conn, err := dialPluginSock(ctx, sock, os.Getppid()); err == nil {
		conn.Close()
		t.Fatal("the gRPC dialer must refuse the impostor too")
	}
	if err := waitForSocket(ctx, sock, make(chan struct{}), os.Getpid()); err != nil {
		t.Fatalf("the plugin's own listener must pass: %v", err)
	}
}
