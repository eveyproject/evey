package secretbox

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A read-only key file others can read loses the others' rights and stays
// read-only.
func TestLoadOrCreateKeepsAReadOnlyKeyFileReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.key")
	first := LoadOrCreate(path)
	if first.Err != nil {
		t.Fatalf("creation: %v", first.Err)
	}
	if err := os.Chmod(path, 0o444); err != nil { //nolint:gosec // the loose mode under test
		t.Fatal(err)
	}
	res := LoadOrCreate(path)
	if res.Err != nil || res.Created || res.Keyring.CurrentKID() != first.Keyring.CurrentKID() {
		t.Fatalf("reload: %+v", res)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o400 {
		t.Fatalf("mode %04o after a load", mode)
	}
}

// A key file whose rights cannot be changed (a read-only mount, a file of
// another user) is loaded all the same: one warning, no error, the key kept
// and the file left as it was.
func TestLoadOrCreateOnlyWarnsWhenTheKeyFileCannotBeClosed(t *testing.T) {
	for _, refusal := range []error{syscall.EPERM, syscall.EROFS} {
		var logs bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		realChmod := chmodKeyFile

		path := filepath.Join(t.TempDir(), "secrets.key")
		first := LoadOrCreate(path)
		if first.Err != nil {
			t.Fatalf("creation: %v", first.Err)
		}
		if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // the loose mode under test
			t.Fatal(err)
		}
		chmodKeyFile = func(name string, _ os.FileMode) error {
			return &os.PathError{Op: "chmod", Path: name, Err: refusal}
		}
		res := LoadOrCreate(path)
		chmodKeyFile = realChmod
		slog.SetDefault(prev)

		if res.Err != nil || res.Created || res.Keyring == nil || res.Keyring.CurrentKID() != first.Keyring.CurrentKID() {
			t.Fatalf("%v: reload: %+v", refusal, res)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o644 {
			t.Fatalf("%v: mode %04o, the file was changed", refusal, mode)
		}
		if n := strings.Count(logs.String(), "cannot be fixed"); n != 1 || strings.Contains(logs.String(), "level=ERROR") {
			t.Fatalf("%v: warned %d times: %s", refusal, n, logs.String())
		}
	}
}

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
