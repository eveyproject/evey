package pluginrunner

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

// isolationCase is one sandbox setting and the walls it must put up.
type isolationCase struct {
	mode, uidSep string
	// fsWall: the plugin sees only its own files (Landlock or bubblewrap).
	fsWall bool
	// uidWall: the plugin runs under a uid of its own.
	uidWall bool
}

// probeReport is what testdata/isolation/probe prints.
type probeReport struct {
	Name     string            `json:"name"`
	UID      int               `json:"uid"`
	TmpDir   string            `json:"tmpdir"`
	Mark     string            `json:"mark"`
	ShimSeen bool              `json:"shim"`
	Results  map[string]string `json:"results"`
}

// TestSandboxIsolation starts a probe plugin in every sandbox setting and
// checks each wall from inside: the probe tries to read a server secret, the
// server's environment, another plugin's files and temporary files, to write
// outside its own directories, to start a process, signal the server, open a
// TCP connection and take the server's uid. It must also come up: the server
// reaches its socket and initializes it, and it reads its own package even
// when the zip stored a file for its owner only.
//
// Skipped unless EVEY_TEST_ISOLATION_PROBE names the built probe (make
// plugin-runtimes-itest, run by CI). The script runs it twice: once where
// Landlock works, and once with Landlock refused by the container's seccomp
// profile (EVEY_TEST_NO_LANDLOCK=1), the case of an old NAS kernel where only
// uid separation and seccomp stand.
func TestSandboxIsolation(t *testing.T) {
	probeBin := os.Getenv("EVEY_TEST_ISOLATION_PROBE")
	if probeBin == "" {
		t.Skip("EVEY_TEST_ISOLATION_PROBE unset (make plugin-runtimes-itest)")
	}
	require.NotZero(t, os.Getuid(), "uid separation applies to a non-root server only")
	probe, err := os.ReadFile(probeBin) //nolint:gosec // test-supplied path
	require.NoError(t, err)
	// The server's host side makes the socket base at boot, before any plugin
	// (pluginhost, 0755): a separated plugin traverses it to reach its socket.
	require.NoError(t, os.MkdirAll(sockDir, 0o755))            //nolint:gosec // traversed by plugin uids
	require.NoError(t, os.Chmod(filepath.Dir(sockDir), 0o755)) //nolint:gosec // as pluginhost leaves it

	var cases []isolationCase
	if os.Getenv("EVEY_TEST_NO_LANDLOCK") == "1" {
		require.Error(t, ProbeSandbox(sandboxModeLandlock), "landlock mode must refuse a kernel without Landlock")
		cases = []isolationCase{
			{mode: sandboxModeBasic, uidSep: uidSepAuto, uidWall: true},
			// Uid separation turned off: seccomp is the only wall left.
			{mode: sandboxModeBasic, uidSep: uidSepOff},
		}
	} else {
		cases = []isolationCase{
			{mode: sandboxModeLandlock, uidSep: uidSepAuto, fsWall: true},
			{mode: sandboxModeLandlock, uidSep: uidSepOn, fsWall: true, uidWall: true},
			{mode: sandboxModeBubblewrap, uidSep: uidSepAuto, fsWall: true},
			{mode: sandboxModeStrict, uidSep: uidSepAuto, fsWall: true},
			// Basic still layers Landlock where the kernel has it.
			{mode: sandboxModeBasic, uidSep: uidSepAuto, fsWall: true, uidWall: true},
		}
	}

	for _, c := range cases {
		t.Run(c.mode+"/uid-"+c.uidSep, func(t *testing.T) {
			if err := ProbeSandbox(c.mode); err != nil {
				if c.mode != sandboxModeBubblewrap && c.mode != sandboxModeStrict {
					t.Fatalf("%s unusable here: %v", c.mode, err)
				}
				t.Skipf("%s unusable here: %v", c.mode, err)
			}
			runIsolationCase(t, c, probe)
		})
	}
}

func runIsolationCase(t *testing.T, c isolationCase, probe []byte) {
	// Not under /tmp: the bwrap sandbox mounts a fresh tmpfs there.
	wd, err := os.Getwd()
	require.NoError(t, err)
	root, err := os.MkdirTemp(wd, "evey-iso-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	require.NoError(t, os.Chmod(root, 0o755)) //nolint:gosec // a separated plugin must traverse it

	secret := filepath.Join(root, "server", "secret.key")
	require.NoError(t, os.MkdirAll(filepath.Dir(secret), 0o755)) //nolint:gosec // the 0600 file is the wall
	require.NoError(t, os.WriteFile(secret, []byte("server-secret"), 0o600))

	pluginsDir := filepath.Join(root, "plugins")
	sibling := filepath.Join(pluginsDir, "plg-iso-other", "data.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(sibling), 0o755))     //nolint:gosec // plugin dirs are 0755
	require.NoError(t, os.WriteFile(sibling, []byte("other"), 0o644)) //nolint:gosec // as extracted

	openDir := filepath.Join(root, "open")
	require.NoError(t, os.Mkdir(openDir, 0o755))
	require.NoError(t, os.Chmod(openDir, 0o777)) //nolint:gosec // writable by anyone, as /tmp

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	// What the probe is denied must be reachable without the sandbox.
	for _, f := range []string{secret, sibling, "/proc/self/environ"} {
		_, readErr := os.ReadFile(f) //nolint:gosec // test fixtures
		require.NoError(t, readErr, f)
	}
	conn, err := net.Dial("tcp", lis.Addr().String())
	require.NoError(t, err)
	_ = conn.Close()

	var mu sync.Mutex
	ipc := map[string]chan error{}
	ipcResult := func(id string) chan error {
		mu.Lock()
		defer mu.Unlock()
		if ipc[id] == nil {
			ipc[id] = make(chan error, 1)
		}
		return ipc[id]
	}
	r := NewRunner(pluginsDir).WithSandboxMode(c.mode).WithUIDSeparation(c.uidSep).
		WithIPCCallback(func(id string, err error) { ipcResult(id) <- err })

	tg := map[string]any{
		"secret": secret, "sibling": sibling, "open_dir": openDir,
		"server_pid": os.Getpid(), "server_uid": os.Getuid(), "tcp": lis.Addr().String(),
	}
	start := func(name, neighbour string) probeReport {
		id := "plg-iso-" + name
		tg["plugin_name"], tg["neighbour"] = name, neighbour
		cfg, err := json.Marshal(tg)
		require.NoError(t, err)
		installDir := filepath.Join(pluginsDir, id)
		require.NoError(t, NewZipInstaller().Extract(probeZip(t, probe, cfg), installDir))

		p := &plugin.Plugin{ID: id, Name: name, Entrypoint: "probe", InstallDir: installDir}
		require.NoError(t, r.Start(context.Background(), p))
		t.Cleanup(func() { _ = r.Kill(id) })

		var rep probeReport
		if !assert.Eventually(t, func() bool {
			_, line, ok := strings.Cut(crashTail(r, id), "PROBE-REPORT ")
			if !ok {
				return false
			}
			line, _, _ = strings.Cut(line, "\n")
			return json.Unmarshal([]byte(line), &rep) == nil
		}, 30*time.Second, 100*time.Millisecond) {
			// The runner's verdict carries the exit reason once the process is gone.
			var ipcErr error
			select {
			case ipcErr = <-ipcResult(id):
			default:
			}
			t.Fatalf("%s never reported: %v; it printed: %s", id, ipcErr, crashTail(r, id))
		}
		select {
		case err := <-ipcResult(id):
			require.NoError(t, err, "the server must reach and initialize %s", id)
		case <-time.After(30 * time.Second):
			t.Fatalf("the server never reached the socket of %s", id)
		}
		t.Logf("%s uid=%d shim=%v %v", id, rep.UID, rep.ShimSeen, rep.Results)

		if c.mode == sandboxModeLandlock || c.mode == sandboxModeBasic {
			want := os.Getuid()
			if c.uidWall {
				want = pluginUIDFor(id)
			}
			assert.Equal(t, want, rep.UID, "uid of %s", id)
		}
		// The shim is preloaded in every mode but plain bubblewrap.
		assert.Equal(t, c.mode != sandboxModeBubblewrap, rep.ShimSeen, "seccomp shim in %s", id)
		return rep
	}

	first := start("a", "")
	second := start("b", first.Mark)

	walled := c.fsWall || c.uidWall
	for _, rep := range []probeReport{first, second} {
		res := rep.Results
		allowed := func(key string) {
			t.Helper()
			assert.Equal(t, "ok", res[key], "%s: %s must work", rep.Name, key)
		}
		denied := func(key string, wall bool) {
			t.Helper()
			if wall {
				assert.NotEqual(t, "ok", res[key], "%s: %s must be refused", rep.Name, key)
			}
		}
		allowed("read_own_package")
		allowed("write_tmpdir")
		denied("read_server_secret", walled)
		denied("read_server_environ", walled)
		denied("read_sibling_plugin", c.fsWall)
		denied("write_open_dir", c.fsWall)
		denied("spawn_process", true)
		denied("signal_server", true)
		denied("tcp_connect", true)
		denied("setuid_server", c.uidWall)
	}
	require.Contains(t, second.Results, "read_neighbour_tmp")
	if walled {
		assert.NotEqual(t, "ok", second.Results["read_neighbour_tmp"], "a plugin must not read another's temporary files")
	}
}

// probeZip packs the probe the way a plugin is distributed, with modes for
// the owner only: extraction must still let a separated uid run and read it.
func probeZip(t *testing.T, probe, cfg []byte) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "probe.zip")
	f, err := os.Create(out) //nolint:gosec // test temp dir
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, e := range []struct {
		name string
		mode os.FileMode
		data []byte
	}{{"probe", 0o700, probe}, {"probe.json", 0o600, cfg}} {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		require.NoError(t, err)
		_, err = w.Write(e.data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())
	return out
}
