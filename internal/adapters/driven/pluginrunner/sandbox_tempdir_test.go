package pluginrunner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// sandboxTempDir gives a sandbox test a directory a separated plugin can
// traverse. Not under /tmp: the bwrap sandbox mounts a fresh tmpfs there. Not
// under internal/ or cmd/ either: tests of other packages walk those trees at
// the same time, and fail on a directory that vanishes under them.
func sandboxTempDir(t *testing.T, pattern string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, "go.mod"))
	dir, err := os.MkdirTemp(root, pattern)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	require.NoError(t, os.Chmod(dir, 0o755)) //nolint:gosec // the plugin may run under evey-plugin and must traverse it
	return dir
}
