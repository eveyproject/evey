package config

import (
	"testing"

	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// The secrets are the keys declared one by one; a name that only looks like a
// credential is an ordinary setting, stored and read as it is.
func TestIsSecretKey(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"api.tmdb_key", true},
		{"api.omdb_key", true},
		{"api.opensubtitles_key", true},
		{"api.tidb_key", true},
		{"smtp.password", true},
		{"vapid.private_key", true},
		// Named like a credential, never declared: not a secret.
		{"some.api_token", false},
		{"provider.client_secret", false},
		{"mediarequest.requester_ref_key", false},
		{"API.TMDB_KEY", false},
		{"  api.tmdb_key  ", false},
		{"push.vapid_public_key", false},
		{"vapid.public_key", false},
		// Ordinary settings.
		{"smtp.host", false},
		{"smtp.username", false},
		{"server.name", false},
		{"transcoding.max_concurrent", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsSecretKey(c.key); got != c.want {
			t.Errorf("IsSecretKey(%q) = %v, want %v", c.key, got, c.want)
		}
	}
}

func TestSecretKeysAreTheDeclaredOnes(t *testing.T) {
	got := SecretKeys()
	for _, k := range []string{"api.omdb_key", "api.opensubtitles_key", "api.tidb_key", "api.tmdb_key", "smtp.password", "vapid.private_key"} {
		found := false
		for _, g := range got {
			found = found || g == k
		}
		if !found {
			t.Errorf("%s is not declared: %v", k, got)
		}
	}
}

// A setting named *_key that is not declared is written and read in clear;
// a declared one is sealed at write and opened at the point of use.
func TestSealerSealsOnlyDeclaredSecrets(t *testing.T) {
	box := newTestBox(t)
	seal := SecretSealer(box)

	plain, err := seal("mediarequest.requester_ref_key", "0123abcd")
	if err != nil || plain != "0123abcd" {
		t.Fatalf("an undeclared *_key setting was changed: %q %v", plain, err)
	}
	if got, ok := OpenSecret(box, "mediarequest.requester_ref_key", plain); !ok || got != "0123abcd" {
		t.Fatalf("read back %q %v", got, ok)
	}
	if MaskSecretValue("mediarequest.requester_ref_key", plain) != plain {
		t.Fatal("an undeclared setting is masked")
	}

	sealed, err := seal(KeyTMDBAPIKey, "tmdb-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if !secretbox.IsSealed(sealed) || sealed == "tmdb-secret-value" {
		t.Fatalf("a declared secret was stored in clear: %q", sealed)
	}
	if got, ok := OpenSecret(box, KeyTMDBAPIKey, sealed); !ok || got != "tmdb-secret-value" {
		t.Fatalf("a declared secret read back %q %v", got, ok)
	}
	// Sealed for one key, it does not open under another.
	if _, ok := OpenSecret(box, KeyOMDbAPIKey, sealed); ok {
		t.Fatal("a sealed value opened under another key")
	}
}

func TestMaskSecretValue(t *testing.T) {
	if got := MaskSecretValue("api.tmdb_key", "abcdef123456"); got != SecretMask {
		t.Errorf("a set secret must be masked, got %q", got)
	}
	// An unset key must not be reported as configured.
	if got := MaskSecretValue("api.tmdb_key", ""); got != "" {
		t.Errorf("an empty secret must stay empty, got %q", got)
	}
	if got := MaskSecretValue("smtp.host", "smtp.example.com"); got != "smtp.example.com" {
		t.Errorf("a non-secret must pass through, got %q", got)
	}
}

func TestShouldKeepStoredSecret(t *testing.T) {
	if !ShouldKeepStoredSecret("smtp.password", SecretMask) {
		t.Error("echoing the mask back must leave the stored secret alone")
	}
	if ShouldKeepStoredSecret("smtp.password", "hunter2") {
		t.Error("a real new value must be written")
	}
	// Clearing a credential has to keep working.
	if ShouldKeepStoredSecret("smtp.password", "") {
		t.Error("an empty value must clear the secret, not be ignored")
	}
	// The mask is only special on a secret key.
	if ShouldKeepStoredSecret("smtp.host", SecretMask) {
		t.Error("the mask has no meaning on a non-secret key")
	}
}

// keyringBox is a shared.SecretBox over a real keyring.
type keyringBox struct{ k *secretbox.Keyring }

func (b keyringBox) Seal(aad, plaintext string) (string, error) { return b.k.Seal(aad, plaintext) }

func (b keyringBox) Open(aad, stored string) (string, bool) {
	if !secretbox.IsSealed(stored) {
		return stored, true
	}
	v, err := b.k.Open(aad, stored)
	return v, err == nil
}

func newTestBox(t *testing.T) keyringBox {
	t.Helper()
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring, err := secretbox.NewKeyring([]secretbox.Key{key})
	if err != nil {
		t.Fatal(err)
	}
	return keyringBox{ring}
}
