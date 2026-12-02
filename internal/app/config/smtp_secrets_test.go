package config_test

import (
	"context"
	"testing"

	appconfig "github.com/eveyproject/evey/internal/app/config"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	"github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

func smtpBox(t *testing.T) *appsecrets.Service {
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

// The live settings never hold the password: the listing shows it masked,
// and it is read with OpenSecret for a send.
func TestLiveSMTPKeepsPasswordSealedUntilSend(t *testing.T) {
	ctx := context.Background()
	box := smtpBox(t)
	sealed, err := appconfig.SecretSealer(box)(appconfig.KeySMTPPassword, "pa ss")
	if err != nil {
		t.Fatal(err)
	}
	repo := fakes.NewFakeServerConfigRepository()
	_ = repo.Set(ctx, appconfig.KeySMTPHost, "mail.example")
	_ = repo.Set(ctx, appconfig.KeySMTPPassword, sealed)

	live := appconfig.NewLiveSMTP(ctx, repo, appconfig.SMTPSettings{}, false).WithSecretBox(box)
	if got := live.Current().Password; got != appconfig.SecretMask {
		t.Fatalf("cached password = %q, want the mask", got)
	}
	if got := live.WithPassword(ctx, live.Current()).Password; got != "pa ss" {
		t.Fatalf("send password = %q", got)
	}
	// Key lost: the password reads as unset.
	live.WithSecretBox(smtpBox(t))
	if got := live.WithPassword(ctx, live.Current()).Password; got != "" {
		t.Fatalf("undecryptable password = %q", got)
	}
	// An environment password (never stored) passes through.
	env := appconfig.NewLiveSMTP(ctx, nil, appconfig.SMTPSettings{Host: "h", Password: "env-pw"}, false).WithSecretBox(box)
	if got := env.WithPassword(ctx, env.Current()).Password; got != "env-pw" {
		t.Fatalf("env password = %q", got)
	}
}
