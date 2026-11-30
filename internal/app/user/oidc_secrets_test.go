package user_test

import (
	"context"
	"testing"

	appconfig "github.com/eveyproject/evey/internal/app/config"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

func oidcBox(t *testing.T) *appsecrets.Service {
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

func TestOIDCSettingsDecryptClientSecretAtLoad(t *testing.T) {
	ctx := context.Background()
	box := oidcBox(t)
	sealed, err := appconfig.SecretSealer(box)(appuser.OIDCKeyClientSecret, "client-s3cret")
	if err != nil {
		t.Fatal(err)
	}
	repo := fakes.NewFakeServerConfigRepository()
	_ = repo.Set(ctx, appuser.OIDCKeyClientSecret, sealed)
	_ = repo.Set(ctx, appuser.OIDCKeyIssuer, "https://id.example")

	cfg, err := appuser.OIDCSettingsSource{Store: repo, Secrets: box}.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ClientSecret != "client-s3cret" || cfg.ClientSecretNeedsReentry {
		t.Fatalf("cfg secret %q reentry %v", cfg.ClientSecret, cfg.ClientSecretNeedsReentry)
	}
	cfg, err = appuser.OIDCSettingsSource{Store: repo, Secrets: oidcBox(t)}.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ClientSecret != "" || !cfg.ClientSecretNeedsReentry || cfg.MissingField() != "client_id" && cfg.MissingField() != "client_secret" {
		t.Fatalf("lost key: secret %q reentry %v missing %q", cfg.ClientSecret, cfg.ClientSecretNeedsReentry, cfg.MissingField())
	}
}
