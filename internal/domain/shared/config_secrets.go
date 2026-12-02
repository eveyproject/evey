package shared

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// The server_config keys whose value is a credential, declared one by one
// where each one is defined (appconfig.RegisterSecretKey). The store seals
// them at write and never hands their value to an ordinary read: Get refuses
// them with ErrSecretRead, List shows SecretMask in their place, and only
// ServerConfigSecretReader.GetSealedSecret returns the sealed value, for
// appconfig.OpenSecret (and the boot sweep) to open.
var (
	secretKeysMu sync.RWMutex
	secretKeys   = map[string]struct{}{}
)

// ErrSecretRead refuses an ordinary read of a declared secret: the stored
// value is sealed, and a caller reading it as a setting would get ciphertext
// without an error.
var ErrSecretRead = errors.New("declared secret: read it with appconfig.OpenSecret")

// SecretMask stands for a set secret wherever a value is listed, and is the
// sentinel a form sends back to keep the stored one. Fixed width, it tells
// nothing of the real value, not even its length.
const SecretMask = "••••••••" //nolint:gosec // a display mask, not a credential

// RegisterSecretKey declares key as a credential and returns it.
func RegisterSecretKey(key string) string {
	secretKeysMu.Lock()
	defer secretKeysMu.Unlock()
	secretKeys[key] = struct{}{}
	return key
}

// IsSecretKey reports a declared secret.
func IsSecretKey(key string) bool {
	secretKeysMu.RLock()
	defer secretKeysMu.RUnlock()
	_, ok := secretKeys[key]
	return ok
}

// SecretKeys lists the declared secrets, sorted.
func SecretKeys() []string {
	secretKeysMu.RLock()
	defer secretKeysMu.RUnlock()
	out := make([]string, 0, len(secretKeys))
	for k := range secretKeys {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ServerConfigSecretReader hands out the stored (sealed) value of a declared
// secret. Only appconfig.OpenSecret and the secrets sweep call it; a guard
// test refuses any other caller.
type ServerConfigSecretReader interface {
	GetSealedSecret(ctx context.Context, key string) (*ServerConfigEntry, error)
}

// ListedValue is what a listing shows for an entry: the value of an ordinary
// setting, SecretMask for a set secret, "" for an empty one.
func ListedValue(key, value string) string {
	if value == "" || !IsSecretKey(key) {
		return value
	}
	return SecretMask
}
