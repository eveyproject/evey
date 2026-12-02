package grpcapi

import (
	"context"
	"github.com/eveyproject/evey/internal/domain/shared"
	"testing"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appconfig "github.com/eveyproject/evey/internal/app/config"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// sealingConfigRepo stands in for the postgres store with its sealer wired.
type sealingConfigRepo struct {
	*sharedfakes.FakeServerConfigRepository
	seal func(key, value string) (string, error)
}

func (r sealingConfigRepo) Set(ctx context.Context, key, value string) error {
	v, err := r.seal(key, value)
	if err != nil {
		return err
	}
	return r.FakeServerConfigRepository.Set(ctx, key, v)
}

func newSecretBoxForTest(t *testing.T) *appsecrets.Service {
	t.Helper()
	k, err := secretbox.GenerateKey()
	require.NoError(t, err)
	ring, err := secretbox.NewKeyring([]secretbox.Key{k})
	require.NoError(t, err)
	return appsecrets.New(secretbox.LoadResult{Keyring: ring})
}

func TestServerConfigSecretsMaskedAndReentryFlagged(t *testing.T) {
	ctx := context.Background()
	writer := newSecretBoxForTest(t)
	inner := sharedfakes.NewFakeServerConfigRepository()
	repo := sealingConfigRepo{inner, appconfig.SecretSealer(writer)}

	h := NewServerConfigHandler(appconfig.NewService(repo, appconfig.WithSecretBox(writer)))
	_, err := h.SetServerConfigEntry(ctx, &eveyv1.SetServerConfigEntryRequest{Key: "api.tmdb_key", Value: "tmdb-123"})
	require.NoError(t, err)
	stored, _ := inner.GetSealedSecret(ctx, "api.tmdb_key")
	require.True(t, secretbox.IsSealed(stored.Value), "stored in clear")

	list, err := h.ListServerConfigEntries(ctx, &eveyv1.ListServerConfigEntriesRequest{})
	require.NoError(t, err)
	require.Len(t, list.Entries, 1)
	assert.Equal(t, appconfig.SecretMask, list.Entries[0].Value)
	assert.False(t, list.Entries[0].NeedsReentry)

	// Another master key (the old one lost): flagged, still masked.
	h = NewServerConfigHandler(appconfig.NewService(repo, appconfig.WithSecretBox(newSecretBoxForTest(t))))
	got, err := h.GetServerConfigEntry(ctx, &eveyv1.GetServerConfigEntryRequest{Key: "api.tmdb_key"})
	require.NoError(t, err)
	assert.True(t, got.NeedsReentry)
	assert.Equal(t, appconfig.SecretMask, got.Value)

	// No master key: the write is refused with a clear code, nothing stored.
	noKey := appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	repo.seal = appconfig.SecretSealer(noKey)
	h = NewServerConfigHandler(appconfig.NewService(repo, appconfig.WithSecretBox(noKey)))
	_, err = h.SetServerConfigEntry(ctx, &eveyv1.SetServerConfigEntryRequest{Key: "smtp.password", Value: "pw"})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = inner.GetSealedSecret(ctx, "smtp.password")
	require.ErrorIs(t, err, shared.ErrNotFound, "refused secret was stored")
	_, err = h.SetServerConfigEntry(ctx, &eveyv1.SetServerConfigEntryRequest{Key: "server.name", Value: "ok"})
	require.NoError(t, err, "a non-secret write must still work without a key")
}

type fixedSecretsStatus appsecrets.Status

func (f fixedSecretsStatus) Status(context.Context) appsecrets.Status { return appsecrets.Status(f) }

func TestSecretsStatusToProto(t *testing.T) {
	p := secretsStatusToProto(appsecrets.Status{KeyOK: false, KeyError: "bad", Unreadable: []appsecrets.Unreadable{
		{Kind: appsecrets.KindWebhook, Ref: "w1", Field: "secret", Label: "Hook"},
	}})
	assert.False(t, p.KeyOk)
	assert.Equal(t, "bad", p.KeyError)
	require.Len(t, p.NeedsReentry, 1)
	assert.Equal(t, "webhook", p.NeedsReentry[0].Kind)
	assert.Equal(t, "Hook", p.NeedsReentry[0].Label)
	var _ SecretsStatusSource = fixedSecretsStatus{}
}
