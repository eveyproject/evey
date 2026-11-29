package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"

	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	"github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

func lanTestBox(t *testing.T) *appsecrets.Service {
	t.Helper()
	k, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring, err := secretbox.NewKeyring([]secretbox.Key{k})
	if err != nil {
		t.Fatal(err)
	}
	return appsecrets.New(secretbox.LoadResult{Keyring: ring})
}

// The key is stored encrypted, decrypted only on the copy the broker gets,
// and kept encrypted when the same endpoint is saved again without it.
func TestLanSecretEncryptedAtRest(t *testing.T) {
	f := newLanFixture(t)
	f.svc.box = lanTestBox(t)
	f.grantHTTPS(t, "key-123456")

	stored := f.repo.rows["plg-1"].Secret
	if !secretbox.IsSealed(stored) || strings.Contains(stored, "key-123456") {
		t.Fatalf("key stored in clear: %q", stored)
	}
	d, err := f.svc.ResolveForFetch(context.Background(), "plg-1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Secret != "key-123456" {
		t.Fatalf("broker got %q", d.Secret)
	}
	if f.repo.rows["plg-1"].Secret != stored {
		t.Fatal("resolving for a fetch changed the stored key")
	}
	view, err := f.svc.Get(context.Background(), "plg-1")
	if err != nil || view.SecretNeedsReentry {
		t.Fatalf("view %+v, %v", view, err)
	}

	// Same endpoint, no key typed: the encrypted key is kept as is.
	if _, err = f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "query", InjectName: "ApiKey",
		ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	}); err != nil {
		t.Fatal(err)
	}
	if f.repo.rows["plg-1"].Secret != stored {
		t.Fatal("kept key was re-encrypted or lost")
	}

	// A typed value shaped like a sealed one is refused, never stored.
	_, err = f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "header", InjectName: "X-Api-Key",
		Secret: stored, ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if !errors.Is(err, ErrLanSecretInvalid) {
		t.Fatalf("want ErrLanSecretInvalid, got %v", err)
	}
}

func TestLanSecretUnreadableAndKeyUnavailable(t *testing.T) {
	f := newLanFixture(t)
	f.svc.box = lanTestBox(t)
	f.grantHTTPS(t, "key-123456")

	// Key lost: another master key.
	f.svc.box = lanTestBox(t)
	view, err := f.svc.Get(context.Background(), "plg-1")
	if err != nil || !view.SecretNeedsReentry {
		t.Fatalf("view %+v, %v", view, err)
	}
	d, err := f.svc.ResolveForFetch(context.Background(), "plg-1")
	if err != nil || d.Secret != "" {
		t.Fatalf("unreadable key must reach the broker as unset: %q, %v", d.Secret, err)
	}
	// An unreadable key is not kept: the admin must type it again.
	_, err = f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "header", InjectName: "X-Api-Key",
		ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if !errors.Is(err, ErrLanSecretRequired) {
		t.Fatalf("want ErrLanSecretRequired, got %v", err)
	}

	// No master key: the write is refused, the stored row left alone.
	before := f.repo.rows["plg-1"].Secret
	f.svc.box = appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	_, err = f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", URL: "https://media.lan:8920", InjectMode: "header", InjectName: "X-Api-Key",
		Secret: "new-key-1", ConfirmedIP: "192.168.1.20", ConfirmedCertSHA256: ssrf.SPKISHA256(f.cert),
	})
	if !errors.Is(err, shared.ErrSecretKeyUnavailable) {
		t.Fatalf("want ErrSecretKeyUnavailable, got %v", err)
	}
	if f.repo.rows["plg-1"].Secret != before {
		t.Fatal("refused write changed the stored key")
	}
}

// The admin config write path stores the secret fields encrypted, keeps an
// unchanged one byte for byte, and reports the fields it cannot decrypt.
func TestPluginConfigSecretsEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	box := lanTestBox(t)
	repo := plgfakes.NewFakePluginRepository()
	if err := repo.Create(ctx, &plugin.Plugin{ID: "p1", ConfigSchema: map[string]any{
		"token": map[string]any{"type": "password"},
		"note":  map[string]any{"type": "string"},
	}}); err != nil {
		t.Fatal(err)
	}
	svc := NewRuntimeService(repo, nil, nil, nil, nil, RuntimeWithSecretBox(box))
	if err := svc.UpdatePluginConfig(ctx, "p1", map[string]any{"token": "tok-1", "note": "hello"}); err != nil {
		t.Fatal(err)
	}
	p, _ := repo.GetByID(ctx, "p1")
	sealed, _ := p.Config["token"].(string)
	if !secretbox.IsSealed(sealed) || p.Config["note"] != "hello" {
		t.Fatalf("config %v", p.Config)
	}
	// The form echoes the stored value back (mask restored): kept as is.
	if err := svc.UpdatePluginConfig(ctx, "p1", map[string]any{"token": sealed, "note": "bye"}); err != nil {
		t.Fatal(err)
	}
	p, _ = repo.GetByID(ctx, "p1")
	if p.Config["token"] != sealed {
		t.Fatal("unchanged secret re-encrypted")
	}
	opened, unreadable := plugin.OpenConfig(box, "p1", p.Config)
	if opened["token"] != "tok-1" || len(unreadable) != 0 {
		t.Fatalf("opened %v unreadable %v", opened, unreadable)
	}

	q := NewQueryService(repo, nil).WithSecretBox(lanTestBox(t))
	res, err := q.GetPluginConfig(ctx, "p1")
	if err != nil || len(res.NeedsReentry) != 1 || res.NeedsReentry[0] != "token" {
		t.Fatalf("needs reentry %v, %v", res, err)
	}

	noKey := NewRuntimeService(repo, nil, nil, nil, nil, RuntimeWithSecretBox(appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})))
	if err := noKey.UpdatePluginConfig(ctx, "p1", map[string]any{"token": "tok-2"}); !errors.Is(err, shared.ErrSecretKeyUnavailable) {
		t.Fatalf("want ErrSecretKeyUnavailable, got %v", err)
	}
}
