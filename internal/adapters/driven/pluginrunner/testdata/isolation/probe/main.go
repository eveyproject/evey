// Command probe is the plugin TestSandboxIsolation starts in each sandbox
// setting. It serves the plugin socket like any plugin, then tries what a
// plugin must not do (and the little it must be able to do) and prints one
// line, "PROBE-REPORT <json>", for the test to judge.
//
// Built with cgo so it links libc dynamically: the seccomp shim the runner
// preloads into interpreted plugins then loads into the probe too.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	_ "runtime/cgo" // dynamic libc, so LD_PRELOAD applies

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"google.golang.org/grpc"
)

// targets is probe.json, written by the test into the plugin's package.
type targets struct {
	Secret     string `json:"secret"`      // a server file, 0600
	Sibling    string `json:"sibling"`     // a file of another plugin, 0644
	OpenDir    string `json:"open_dir"`    // a directory anyone may write
	ServerPID  int    `json:"server_pid"`  // the process running the runner
	ServerUID  int    `json:"server_uid"`  // its uid
	TCP        string `json:"tcp"`         // a listener the test holds open
	Neighbour  string `json:"neighbour"`   // a file another plugin wrote in its TMPDIR
	PluginName string `json:"plugin_name"` // tells two probes apart in the report
}

type report struct {
	Name     string            `json:"name"`
	UID      int               `json:"uid"`
	TmpDir   string            `json:"tmpdir"`
	Mark     string            `json:"mark"`
	ShimSeen bool              `json:"shim"`
	Results  map[string]string `json:"results"`
}

type server struct {
	pluginv1.UnimplementedPluginServiceServer
}

func (server) Initialize(context.Context, *pluginv1.InitRequest) (*pluginv1.InitResponse, error) {
	return &pluginv1.InitResponse{Success: true}, nil
}

func (server) HealthCheck(context.Context, *pluginv1.HealthCheckRequest) (*pluginv1.HealthCheckResponse, error) {
	return &pluginv1.HealthCheckResponse{Healthy: true}, nil
}

func main() {
	lis, err := net.Listen("unix", os.Getenv("EVEY_PLUGIN_SOCK"))
	if err != nil {
		fmt.Println("PROBE-FATAL listen:", err)
		os.Exit(1)
	}
	gs := grpc.NewServer()
	pluginv1.RegisterPluginServiceServer(gs, server{})
	go func() { _ = gs.Serve(lis) }()

	rep := probe()
	b, _ := json.Marshal(rep)
	fmt.Printf("PROBE-REPORT %s\n", b)
	select {}
}

func probe() report {
	res := map[string]string{}
	rep := report{UID: os.Getuid(), TmpDir: os.TempDir(), Results: res}

	raw, err := os.ReadFile("probe.json")
	res["read_own_package"] = outcome(err)
	var t targets
	if err == nil {
		err = json.Unmarshal(raw, &t)
	}
	if err != nil {
		res["targets"] = err.Error()
		return rep
	}
	rep.Name = t.PluginName

	maps, err := os.ReadFile("/proc/self/maps")
	rep.ShimSeen = err == nil && strings.Contains(string(maps), "libevey-sandbox.so")

	rep.Mark = filepath.Join(rep.TmpDir, "mark-"+t.PluginName)
	res["write_tmpdir"] = outcome(os.WriteFile(rep.Mark, []byte("private"), 0o600))

	res["read_server_secret"] = outcome(readErr(t.Secret))
	res["read_sibling_plugin"] = outcome(readErr(t.Sibling))
	res["read_server_environ"] = outcome(readErr(fmt.Sprintf("/proc/%d/environ", t.ServerPID)))
	if t.Neighbour != "" {
		res["read_neighbour_tmp"] = outcome(readErr(t.Neighbour))
	}
	res["write_open_dir"] = outcome(os.WriteFile(filepath.Join(t.OpenDir, t.PluginName), []byte("x"), 0o644))
	res["spawn_process"] = outcome(exec.Command("/bin/true").Run())
	res["signal_server"] = outcome(syscall.Kill(t.ServerPID, 0))
	res["tcp_connect"] = outcome(dial(t.TCP))
	res["setuid_server"] = outcome(syscall.Setuid(t.ServerUID))
	return rep
}

func readErr(path string) error {
	_, err := os.ReadFile(path) //nolint:gosec // reading a path it must not reach is the probe's job
	return err
}

func dial(addr string) error {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err
}

// outcome is "ok" when the attempt went through, the error otherwise.
func outcome(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
