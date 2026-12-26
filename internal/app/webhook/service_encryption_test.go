package webhook_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	"github.com/eveyproject/evey/internal/app/webhook"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	webhookdomain "github.com/eveyproject/evey/internal/domain/webhook"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

func encBox(t *testing.T) *appsecrets.Service {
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

// Secret and headers are stored encrypted; a delivery signs with and sends
// the clear values; the admin mask shows nothing of the ciphertext; an
// update echoing the masks keeps the stored values.
func TestWebhookSecretsEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	repo := &fakeWebhookRepo{}
	svc, sender := newTestService(repo, &fakeDeliveryRepo{}, sharedfakes.NewFakeEventBus())
	box := encBox(t)
	svc.SetSecretBox(box)

	cfg := &webhookdomain.Config{Name: "h", URL: "http://hook.example", Events: []string{"*"}, Enabled: true,
		Secret: "whsec-123", Headers: map[string]string{"Authorization": "Bearer abc"}}
	if err := svc.Create(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	stored, _ := repo.GetByID(ctx, cfg.ID)
	for _, v := range []string{stored.Secret, stored.Headers["Authorization"]} {
		if !secretbox.IsSealed(v) || strings.Contains(v, "whsec-123") || strings.Contains(v, "Bearer abc") {
			t.Fatalf("stored in clear: %q", v)
		}
	}
	if got := webhook.MaskSecret(stored.Secret); got != "****" {
		t.Fatalf("mask of an encrypted value = %q", got)
	}
	if svc.NeedsReentry(stored) {
		t.Fatal("readable secret reported")
	}

	if _, err := svc.Test(ctx, cfg.ID); err != nil {
		t.Fatal(err)
	}
	call := sender.Calls()[0]
	if call.Headers["Authorization"] != "Bearer abc" {
		t.Fatalf("header sent %q", call.Headers["Authorization"])
	}
	mac := hmac.New(sha256.New, []byte("whsec-123"))
	mac.Write(call.Body)
	if want := fmt.Sprintf("sha256=%x", mac.Sum(nil)); call.Headers["X-Evey-Signature"] != want {
		t.Fatal("delivery not signed with the clear secret")
	}

	update := &webhookdomain.Config{ID: cfg.ID, Name: "h2", URL: "http://hook.example", Events: []string{"*"}, Enabled: true,
		Secret: "****", Headers: map[string]string{"Authorization": "****"}}
	if err := svc.Update(ctx, update); err != nil {
		t.Fatal(err)
	}
	after, _ := repo.GetByID(ctx, cfg.ID)
	if after.Secret != stored.Secret || after.Headers["Authorization"] != stored.Headers["Authorization"] {
		t.Fatal("masks echoed back replaced the stored values")
	}

	// Key lost: reported, and the delivery goes out without the header.
	svc.SetSecretBox(encBox(t))
	if !svc.NeedsReentry(after) {
		t.Fatal("unreadable secret not reported")
	}
	if _, err := svc.Test(ctx, cfg.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := sender.Calls()[1].Headers["Authorization"]; ok {
		t.Fatal("undecryptable header sent")
	}

	// No master key: a new secret is refused, never stored in clear.
	svc.SetSecretBox(appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile}))
	err := svc.Create(ctx, &webhookdomain.Config{Name: "x", URL: "http://hook.example", Events: []string{"*"}, Secret: "s"})
	if !errors.Is(err, shared.ErrSecretKeyUnavailable) {
		t.Fatalf("want ErrSecretKeyUnavailable, got %v", err)
	}
}
