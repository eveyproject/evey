package config

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/shared/fakes"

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
}

// storeWith is a config store holding what the boot sealer would write.
func storeWith(t *testing.T, box shared.SecretBox, entries map[string]string) *fakes.FakeServerConfigRepository {
	t.Helper()
	repo := fakes.NewFakeServerConfigRepository()
	seal := SecretSealer(box)
	for k, v := range entries {
		stored, err := seal(k, v)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Set(context.Background(), k, stored); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// An ordinary read of a declared secret fails with ErrSecretRead instead of
// handing out the sealed value; OpenSecret reads it; a setting that is not
// declared, *_key or not, reads as it is.
func TestOrdinaryReadOfASecretIsRefused(t *testing.T) {
	ctx := context.Background()
	box := newTestBox(t)
	repo := storeWith(t, box, map[string]string{
		KeyTMDBAPIKey:                    "tmdb-secret-value",
		"mediarequest.requester_ref_key": "0123abcd",
		"server.name":                    "Home",
	})
	svc := NewService(repo, WithSecretBox(box))

	for name, get := range map[string]func(context.Context, string) (*shared.ServerConfigEntry, error){
		"store": repo.Get, "service": svc.Get,
	} {
		e, err := get(ctx, KeyTMDBAPIKey)
		if !errors.Is(err, shared.ErrSecretRead) || e != nil {
			t.Fatalf("%s: ordinary read of a secret gave %v, %v", name, e, err)
		}
		if !strings.Contains(err.Error(), "OpenSecret") || !strings.Contains(err.Error(), KeyTMDBAPIKey) {
			t.Fatalf("%s: the error does not say what to do: %v", name, err)
		}
		for key, want := range map[string]string{"mediarequest.requester_ref_key": "0123abcd", "server.name": "Home"} {
			e, err := get(ctx, key)
			if err != nil || e.Value != want {
				t.Fatalf("%s: setting %s read %v %v", name, key, e, err)
			}
		}
	}

	plain, ok, err := OpenSecret(ctx, repo, box, KeyTMDBAPIKey)
	if err != nil || !ok || plain != "tmdb-secret-value" {
		t.Fatalf("OpenSecret %q %v %v", plain, ok, err)
	}
	if _, _, serr := OpenSecret(ctx, repo, box, "server.name"); serr == nil {
		t.Fatal("OpenSecret read a setting that is not a declared secret")
	}
	if _, _, uerr := OpenSecret(ctx, repo, box, KeyOMDbAPIKey); !errors.Is(uerr, shared.ErrNotFound) {
		t.Fatalf("unset secret: %v", uerr)
	}

	// A listing shows the secret masked, never its value.
	entries, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Key == KeyTMDBAPIKey && e.Value != SecretMask {
			t.Fatalf("listed secret %q", e.Value)
		}
	}
	if svc.NeedsReentry(ctx, &shared.ServerConfigEntry{Key: KeyTMDBAPIKey, Value: SecretMask}) {
		t.Fatal("a readable secret reported as needing re-entry")
	}
	// Sealed for one key, it does not open under another.
	sealed, _ := repo.GetSealedSecret(ctx, KeyTMDBAPIKey)
	if err := repo.Set(ctx, KeyOMDbAPIKey, sealed.Value); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := OpenSecret(ctx, repo, box, KeyOMDbAPIKey); ok {
		t.Fatal("a sealed value opened under another key")
	}
	if !svc.NeedsReentry(ctx, &shared.ServerConfigEntry{Key: KeyOMDbAPIKey, Value: SecretMask}) {
		t.Fatal("an undecryptable secret not reported")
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
