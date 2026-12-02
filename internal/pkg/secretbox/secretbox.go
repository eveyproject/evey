// Package secretbox encrypts the secrets the server stores in its database
// (AES-256-GCM) with a master key kept in a file next to the data, never in
// the database: a dump or a backup on its own holds no usable credential.
//
// A sealed value reads "evey:enc:v1:<kid>:<base64url(nonce||ciphertext)>".
// The additional data names where the value lives (see the AAD helpers), so a
// ciphertext copied into another row or field does not open.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Prefix starts every sealed value.
const Prefix = "evey:enc:v1:"

const (
	keySize   = 32
	nonceSize = 12
	kidBytes  = 4
)

var (
	// ErrNoKey is returned by Seal and Open on a keyring holding no key.
	ErrNoKey = errors.New("secretbox: no master key loaded")
	// ErrUnknownKey: the value was sealed with a key this keyring does not hold.
	ErrUnknownKey = errors.New("secretbox: sealed with an unknown key")
	// ErrOpen: wrong key, wrong context or a damaged value.
	ErrOpen = errors.New("secretbox: value cannot be decrypted")
	// ErrNotSealed: Open was handed a value without the sealed prefix.
	ErrNotSealed = errors.New("secretbox: value is not sealed")
)

// Key is one master key and its short id.
type Key struct {
	ID  string
	Raw []byte
}

// GenerateKey returns a fresh random key.
func GenerateKey() (Key, error) {
	raw := make([]byte, keySize)
	if _, err := rand.Read(raw); err != nil {
		return Key{}, fmt.Errorf("secretbox: generate key: %w", err)
	}
	id := make([]byte, kidBytes)
	if _, err := rand.Read(id); err != nil {
		return Key{}, fmt.Errorf("secretbox: generate key id: %w", err)
	}
	return Key{ID: hex.EncodeToString(id), Raw: raw}, nil
}

// Keyring holds the current key, which seals, and older keys, which only open.
type Keyring struct {
	current Key
	byID    map[string]cipher.AEAD
}

// NewKeyring builds a keyring; keys[0] is the current key.
func NewKeyring(keys []Key) (*Keyring, error) {
	if len(keys) == 0 {
		return nil, ErrNoKey
	}
	k := &Keyring{current: keys[0], byID: make(map[string]cipher.AEAD, len(keys))}
	for _, key := range keys {
		if !validKID(key.ID) {
			return nil, fmt.Errorf("secretbox: invalid key id %q", key.ID)
		}
		if len(key.Raw) != keySize {
			return nil, fmt.Errorf("secretbox: key %s is %d bytes, want %d", key.ID, len(key.Raw), keySize)
		}
		if _, dup := k.byID[key.ID]; dup {
			return nil, fmt.Errorf("secretbox: key id %s listed twice", key.ID)
		}
		block, err := aes.NewCipher(key.Raw)
		if err != nil {
			return nil, fmt.Errorf("secretbox: %w", err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("secretbox: %w", err)
		}
		k.byID[key.ID] = aead
	}
	return k, nil
}

// CurrentKID is the id of the key new values are sealed with.
func (k *Keyring) CurrentKID() string {
	if k == nil {
		return ""
	}
	return k.current.ID
}

// Seal encrypts plaintext bound to aad with the current key.
func (k *Keyring) Seal(aad, plaintext string) (string, error) {
	if k == nil {
		return "", ErrNoKey
	}
	aead := k.byID[k.current.ID]
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secretbox: nonce: %w", err)
	}
	out := aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return Prefix + k.current.ID + ":" + base64.RawURLEncoding.EncodeToString(out), nil
}

// Open decrypts a sealed value bound to aad with whichever key sealed it.
func (k *Keyring) Open(aad, sealed string) (string, error) {
	if k == nil {
		return "", ErrNoKey
	}
	kid, payload, ok := split(sealed)
	if !ok {
		return "", ErrNotSealed
	}
	aead, found := k.byID[kid]
	if !found {
		return "", ErrUnknownKey
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || len(raw) < nonceSize+aead.Overhead() {
		return "", ErrOpen
	}
	plain, err := aead.Open(nil, raw[:nonceSize], raw[nonceSize:], []byte(aad))
	if err != nil {
		return "", ErrOpen
	}
	return string(plain), nil
}

// IsSealed reports whether s carries the sealed prefix.
func IsSealed(s string) bool { return strings.HasPrefix(s, Prefix) }

// KeyID returns the id of the key a sealed value names.
func KeyID(sealed string) (string, bool) {
	kid, _, ok := split(sealed)
	return kid, ok
}

func split(sealed string) (kid, payload string, ok bool) {
	if !IsSealed(sealed) {
		return "", "", false
	}
	rest := sealed[len(Prefix):]
	kid, payload, ok = strings.Cut(rest, ":")
	if !ok || !validKID(kid) || payload == "" {
		return "", "", false
	}
	return kid, payload, true
}

func validKID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// The contexts a sealed value is bound to, one per place a secret lives.

func ServerConfigAAD(key string) string { return "server_config:" + key }

func PluginConfigAAD(pluginID, field string) string {
	return "plugin_config:" + pluginID + ":" + field
}

// PluginLanAAD binds a LAN source's key to its plugin and its source: a key
// copied onto another source of the same plugin does not open.
func PluginLanAAD(pluginID, sourceID string) string {
	return "plugin_lan:" + pluginID + ":" + sourceID
}

func WebhookSecretAAD(webhookID string) string { return "webhook:" + webhookID + ":secret" }

func WebhookHeaderAAD(webhookID, name string) string {
	return "webhook:" + webhookID + ":header:" + name
}

// AutomationSecretAAD binds an automation's key (the HMAC secret of a webhook
// action, the injected key of a request action) to that automation.
func AutomationSecretAAD(automationID string) string { return "automation:" + automationID + ":secret" }
