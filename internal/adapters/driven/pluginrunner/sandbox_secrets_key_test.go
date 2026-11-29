package pluginrunner

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/stretchr/testify/require"
)

// The master key that encrypts the secrets stored in the database sits in
// the data directory (image default). No sandbox allowlist may reach it: a
// plugin reading it could decrypt every secret of a database dump.
const secretsKeyPath = "/data/keys/secrets.key"

func coversPath(granted, target string) bool {
	g := filepath.Clean(granted)
	return g == target || g == "/" || strings.HasPrefix(target, g+"/")
}

func TestLandlockAllowlistExcludesSecretsKey(t *testing.T) {
	t.Setenv("EVEY_PLUGIN_LAUNCHER", "/bin/true")
	r := NewRunner().WithSandboxMode(sandboxModeLandlock).WithAllowMissingSandbox(true)
	p := &plugin.Plugin{
		ID:          "importer",
		InstallDir:  "/data/plugins/importer",
		Permissions: []string{"network", plugin.PermissionNetworkLAN, gpuPerm, "subprocess"},
	}
	cmd := exec.Command("/usr/bin/node", "/data/plugins/importer/main.js")
	cleanup, err := r.applyLandlockSandbox(context.Background(), p, cmd)
	require.NoError(t, err)
	if cleanup != nil {
		cleanup()
	}
	pathFlags := map[string]bool{"-ro": true, "-rw": true, "-ro-file": true, "-dev": true, "-render-dev": true}
	granted := 0
	for i := range len(cmd.Args) - 1 {
		if cmd.Args[i] == "--" {
			break
		}
		if pathFlags[cmd.Args[i]] {
			granted++
			require.Falsef(t, coversPath(cmd.Args[i+1], secretsKeyPath), "%s %s reaches %s", cmd.Args[i], cmd.Args[i+1], secretsKeyPath)
		}
	}
	require.Positive(t, granted, "no allowlist entry parsed: the argv shape changed")
}

func TestBwrapMountsExcludeSecretsKey(t *testing.T) {
	for _, mode := range []string{sandboxModeBubblewrap, sandboxModeStrict} {
		args := buildBwrapCmd("/data/plugins/importer", "/tmp/evey/plugins/importer", mode)
		require.NotNil(t, args, mode)
		args = withBwrapReadOnly(args, []string{"/opt/runtime"})
		binds := 0
		for i := range len(args) - 1 {
			switch args[i] {
			case "--ro-bind", "--ro-bind-try", "--bind", "--bind-try", "--dev-bind", "--dev-bind-try":
				binds++
				require.Falsef(t, coversPath(args[i+1], secretsKeyPath), "%s %s reaches %s (%s)", args[i], args[i+1], secretsKeyPath, mode)
			}
		}
		require.Positive(t, binds, mode)
	}
}
