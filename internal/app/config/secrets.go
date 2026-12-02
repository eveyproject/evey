package config

import (
	"slices"
	"sync"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// secrets.go - which persisted config keys hold a credential, and what the
// admin panel is allowed to see of them.
//
// The store is a generic key/value table (`string value` in the proto), so it
// has no notion of a secret: ListServerConfigEntries handed every row back
// verbatim, which meant the panel - and anything that could read one admin
// response - received the TMDB / OMDb / OpenSubtitles / IntroDB keys and the
// SMTP password in clear. The panel masked them with bullets in the DOM while
// the full value sat in the JSON right behind it.
//
// The predicate lives here, in the app layer, rather than in the handler: two
// entry points already write the same keys, and a masking rule that only one of
// them knows about is a rule that leaks through the other.

// SecretMask is what a secret's value is replaced with on the way out, and the
// sentinel the write path recognises on the way back in. It is deliberately a
// fixed-width string that carries no information about the real value - not
// even its length, which for an API key narrows the provider.
//
// A caller that sends SecretMask back is saying "leave it alone" (see
// ShouldKeepStoredSecret). An operator whose credential is literally eight
// bullet characters cannot change it through the panel; that is the whole cost
// of this design, and it is worth it.
const SecretMask = "••••••••" //nolint:gosec // a display mask, not a credential

// The server_config keys whose value is a credential, declared one by one
// where each one is defined (RegisterSecretKey). Only these are sealed at
// write, swept at boot, masked on the way out and opened at the point of
// use. A key that is not declared is never encrypted, whatever its name: a
// rule on the name sealed every "*_key" setting, including values their
// readers read back as they are, and the next setting named that way by
// accident would have stopped working without an error.
var (
	secretKeysMu sync.RWMutex
	secretKeys   = map[string]struct{}{}
)

// RegisterSecretKey declares key as holding a credential and returns it, so
// a definition reads `KeyX = appconfig.RegisterSecretKey("x.y")`. Called at
// package initialization, before anything reads the store.
func RegisterSecretKey(key string) string {
	secretKeysMu.Lock()
	defer secretKeysMu.Unlock()
	secretKeys[key] = struct{}{}
	return key
}

// SecretKeys lists the declared secret keys, sorted.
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

// IsSecretKey reports whether key is a declared secret (RegisterSecretKey):
// its value is a credential that must never be read back out of the server.
func IsSecretKey(key string) bool {
	secretKeysMu.RLock()
	defer secretKeysMu.RUnlock()
	_, ok := secretKeys[key]
	return ok
}

// MaskSecretValue returns what an admin API may report for key.
//
// An empty value is returned as-is: a key with no value set is not a secret to
// hide, and masking it would tell the panel a credential exists where none
// does - which is how an operator ends up debugging an integration that was
// never configured.
func MaskSecretValue(key, value string) string {
	if value == "" || !IsSecretKey(key) {
		return value
	}
	return SecretMask
}

// ShouldKeepStoredSecret reports whether a write must be ignored because the
// caller is echoing back the mask it was served rather than supplying a new
// value.
//
// Without this, every save from a form that carries all its fields at once -
// the SMTP card sends host, port, username, password, from and tls together -
// would overwrite the stored password with bullets the moment the operator
// changed the port. An empty value is NOT the mask: clearing a field is a
// legitimate way to remove a credential, and it must keep working.
func ShouldKeepStoredSecret(key, value string) bool {
	return IsSecretKey(key) && value == SecretMask
}

// SecretSealer is the server_config store's write hook: a secret key's value
// is stored sealed, never in clear; the write is refused without a master key.
func SecretSealer(box shared.SecretBox) func(key, value string) (string, error) {
	return func(key, value string) (string, error) {
		if box == nil || !IsSecretKey(key) {
			return value, nil
		}
		return box.Seal(secretbox.ServerConfigAAD(key), value)
	}
}

// OpenSecret returns the clear value of a stored config entry, at the point of
// use. ok is false for a secret the server cannot decrypt: treat it as unset.
// A nil box (tests, tools) returns the value as stored.
func OpenSecret(box shared.SecretBox, key, value string) (string, bool) {
	if box == nil || !IsSecretKey(key) {
		return value, true
	}
	return box.Open(secretbox.ServerConfigAAD(key), value)
}

// SecretNeedsReentry reports a stored secret the server cannot decrypt.
func SecretNeedsReentry(box shared.SecretBox, key, value string) bool {
	_, ok := OpenSecret(box, key, value)
	return !ok
}
