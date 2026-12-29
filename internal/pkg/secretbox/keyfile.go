package secretbox

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// The key file holds one "kid:base64key" per line, the first one current, the
// others kept to open values sealed before a rotation. Blank lines and lines
// starting with '#' are ignored.

// ErrMalformedKeyFile: the file exists but is not a valid key list.
var ErrMalformedKeyFile = errors.New("secretbox: malformed key file")

// ParseKeyFile reads a key list.
func ParseKeyFile(data []byte) ([]Key, error) {
	var keys []Key
	for n, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, b64, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("%w: line %d has no key id", ErrMalformedKeyFile, n+1)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return nil, fmt.Errorf("%w: line %d is not base64", ErrMalformedKeyFile, n+1)
		}
		keys = append(keys, Key{ID: strings.TrimSpace(id), Raw: raw})
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no key", ErrMalformedKeyFile)
	}
	if _, err := NewKeyring(keys); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformedKeyFile, err)
	}
	return keys, nil
}

// FormatKeyFile writes a key list, current key first.
func FormatKeyFile(keys []Key) []byte {
	var b strings.Builder
	b.WriteString("# Evey secrets master key. Keep it with your backups, never inside them.\n")
	for _, k := range keys {
		b.WriteString(k.ID + ":" + base64.StdEncoding.EncodeToString(k.Raw) + "\n")
	}
	return []byte(b.String())
}

// LoadResult says what LoadOrCreate found.
type LoadResult struct {
	Keyring *Keyring
	// Created: no file existed and a new key was written.
	Created bool
	// Err is set when a file exists but cannot be used. Keyring is then nil.
	Err error
}

// chmodKeyFile is os.Chmod, replaced by the tests of a file that refuses it.
var chmodKeyFile = os.Chmod

// tightenKeyFile closes a key file others can read, as the JWT key and the
// stream secret are. Only the group's and the others' rights are taken away:
// a file its owner made read-only stays read-only. One that cannot be changed
// (a read-only mount, a file of another user) is still used, with a warning:
// without its key no secret opens.
func tightenKeyFile(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o077 == 0 {
		return
	}
	was := fmt.Sprintf("%04o", info.Mode().Perm())
	closed := info.Mode().Perm() &^ 0o077
	if err := chmodKeyFile(path, closed); err != nil {
		slog.Warn("secrets key has loose permissions that cannot be fixed",
			slog.String("path", path), slog.String("mode", was), slog.Any("err", err))
		return
	}
	slog.Warn("secrets key had loose permissions, closed to other accounts",
		slog.String("path", path), slog.String("mode", was), slog.String("now", fmt.Sprintf("%04o", closed)))
}

// LoadOrCreate loads the key file at path, or creates it (directory 0700,
// file 0600) when it does not exist. A key file others can read is closed. A file that exists but cannot be read
// or parsed is never overwritten: the caller runs without a key.
func LoadOrCreate(path string) LoadResult {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own key path (EVEY_SECRETS_KEY_FILE or the image default), no request input
	switch {
	case err == nil:
		tightenKeyFile(path)
		keys, perr := ParseKeyFile(data)
		if perr != nil {
			return LoadResult{Err: perr}
		}
		ring, rerr := NewKeyring(keys)
		if rerr != nil {
			return LoadResult{Err: rerr}
		}
		return LoadResult{Keyring: ring}
	case !errors.Is(err, fs.ErrNotExist):
		return LoadResult{Err: fmt.Errorf("secretbox: read key file: %w", err)}
	}

	key, err := GenerateKey()
	if err != nil {
		return LoadResult{Err: err}
	}
	if mkErr := os.MkdirAll(filepath.Dir(path), 0o700); mkErr != nil {
		return LoadResult{Err: fmt.Errorf("secretbox: create key directory: %w", mkErr)}
	}
	// O_EXCL: two processes booting at once must not both write a key.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: see ReadFile above
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return LoadOrCreate(path)
		}
		return LoadResult{Err: fmt.Errorf("secretbox: create key file: %w", err)}
	}
	_, werr := f.Write(FormatKeyFile([]Key{key}))
	if serr := f.Sync(); werr == nil {
		werr = serr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		// A half-written key must not be read as malformed at the next boot.
		if rmErr := os.Remove(path); rmErr != nil {
			werr = errors.Join(werr, rmErr)
		}
		return LoadResult{Err: fmt.Errorf("secretbox: write key file: %w", werr)}
	}
	ring, err := NewKeyring([]Key{key})
	if err != nil {
		return LoadResult{Err: err}
	}
	return LoadResult{Keyring: ring, Created: true}
}
