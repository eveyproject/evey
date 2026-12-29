package secretbox

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A key file others can read is closed when it is loaded, once, and keeps
// its key.
func TestLoadOrCreateRepairsLooseKeyFile(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	path := filepath.Join(t.TempDir(), "keys", "secrets.key")
	first := LoadOrCreate(path)
	if first.Err != nil {
		t.Fatalf("creation: %v", first.Err)
	}
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // the loose mode under test
		t.Fatal(err)
	}
	for range 2 {
		res := LoadOrCreate(path)
		if res.Err != nil || res.Created || res.Keyring.CurrentKID() != first.Keyring.CurrentKID() {
			t.Fatalf("reload: %+v", res)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("mode %04o after a load", mode)
		}
	}
	if n := strings.Count(logs.String(), "loose permissions"); n != 1 {
		t.Fatalf("warned %d times: %s", n, logs.String())
	}
}
