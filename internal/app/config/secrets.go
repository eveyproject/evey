package config

import (
	"context"
	"errors"
	"fmt"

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
const SecretMask = shared.SecretMask

// The registry of declared secrets lives in the domain (shared), so the
// store refuses an ordinary read of one; these are its app-layer names.

// RegisterSecretKey declares key as holding a credential and returns it, so
// a definition reads `KeyX = appconfig.RegisterSecretKey("x.y")`. Called at
// package initialization, before anything reads the store. Only declared
// keys are sealed, swept, masked and opened, never a key because of its name.
func RegisterSecretKey(key string) string { return shared.RegisterSecretKey(key) }

// SecretKeys lists the declared secret keys, sorted.
func SecretKeys() []string { return shared.SecretKeys() }

// IsSecretKey reports whether key is a declared secret (RegisterSecretKey).
func IsSecretKey(key string) bool { return shared.IsSecretKey(key) }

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

// OpenSecret is the one way to read a declared secret: it asks the store for
// the sealed value (an ordinary read refuses it, shared.ErrSecretRead) and
// opens it at the point of use. ok is false for a secret the server cannot
// decrypt: treat it as unset. err is shared.ErrNotFound when none is stored,
// or the store's error. A nil box (tests, tools) returns the value as stored.
func OpenSecret(ctx context.Context, store shared.ServerConfigSecretReader, box shared.SecretBox, key string) (plain string, ok bool, err error) {
	if !IsSecretKey(key) {
		return "", false, fmt.Errorf("%s is not a declared secret: read it as a setting", key)
	}
	if store == nil {
		return "", false, errors.New("no config store")
	}
	e, err := store.GetSealedSecret(ctx, key)
	if err != nil {
		return "", false, err
	}
	plain, ok = openSealed(box, key, e.Value)
	return plain, ok, nil
}

// openSealed opens a sealed value read for key.
func openSealed(box shared.SecretBox, key, value string) (string, bool) {
	if box == nil {
		return value, true
	}
	return box.Open(secretbox.ServerConfigAAD(key), value)
}

// SecretNeedsReentry reports a declared secret that is stored but cannot be
// decrypted: the administrator has to type it again.
func SecretNeedsReentry(ctx context.Context, store shared.ServerConfigSecretReader, box shared.SecretBox, key string) bool {
	if !IsSecretKey(key) {
		return false
	}
	_, ok, err := OpenSecret(ctx, store, box, key)
	return err == nil && !ok
}
