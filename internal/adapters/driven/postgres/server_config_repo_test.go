package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	appconfig "github.com/eveyproject/evey/internal/app/config"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServerConfigRepo_Set_Get(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewServerConfigRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Set(ctx, "test.key", "test-value"))

	got, err := repo.Get(ctx, "test.key")
	require.NoError(t, err)
	assert.Equal(t, "test.key", got.Key)
	assert.Equal(t, "test-value", got.Value)
	assert.False(t, got.UpdatedAt.IsZero())
}

func TestServerConfigRepo_Set_Upsert(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewServerConfigRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Set(ctx, "upsert.key", "original"))
	require.NoError(t, repo.Set(ctx, "upsert.key", "updated"))

	got, err := repo.Get(ctx, "upsert.key")
	require.NoError(t, err)
	assert.Equal(t, "updated", got.Value)
}

func TestServerConfigRepo_Delete(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewServerConfigRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Set(ctx, "delete.key", "value"))
	require.NoError(t, repo.Delete(ctx, "delete.key"))

	_, err := repo.Get(ctx, "delete.key")
	assert.ErrorIs(t, err, shared.ErrNotFound)
}

func TestServerConfigRepo_List(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewServerConfigRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Set(ctx, "list.c", "val-c"))
	require.NoError(t, repo.Set(ctx, "list.a", "val-a"))
	require.NoError(t, repo.Set(ctx, "list.b", "val-b"))

	list, err := repo.List(ctx)
	require.NoError(t, err)

	var keys []string
	for _, e := range list {
		if e.Key == "list.a" || e.Key == "list.b" || e.Key == "list.c" {
			keys = append(keys, e.Key)
		}
	}
	require.Len(t, keys, 3)
	assert.Equal(t, []string{"list.a", "list.b", "list.c"}, keys)
}

// failOnKey writes through the real repository but refuses one key, the way
// a database error would hit the second of several writes.
type failOnKey struct {
	*postgres.ServerConfigRepository
	key string
}

func (f failOnKey) Set(ctx context.Context, key, value string) error {
	if key == f.key {
		return errors.New("disk full")
	}
	return f.ServerConfigRepository.Set(ctx, key, value)
}

// A multi-key admin save is all or nothing: when one write fails, the ones
// already made in the same save are rolled back (SSO sign-ups were left
// switched on without the restrictions meant to go with them).
func TestServerConfig_SetManyIsAllOrNothing(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo := postgres.NewServerConfigRepository(db)
	svc := appconfig.NewService(failOnKey{repo, "sso.z_allowed_domains"}, appconfig.WithUnitOfWork(postgres.NewTxUnit(db)))

	err := svc.SetMany(ctx, map[string]string{"sso.a_signup_enabled": "true", "sso.z_allowed_domains": "example.com"})
	require.Error(t, err)
	_, getErr := repo.Get(ctx, "sso.a_signup_enabled")
	require.Error(t, getErr, "the write made before the failure must be rolled back")

	ok := appconfig.NewService(repo, appconfig.WithUnitOfWork(postgres.NewTxUnit(db)))
	require.NoError(t, ok.SetMany(ctx, map[string]string{"sso.a_signup_enabled": "true", "sso.z_allowed_domains": "example.com"}))
	e, err := repo.Get(ctx, "sso.z_allowed_domains")
	require.NoError(t, err)
	assert.Equal(t, "example.com", e.Value)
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

// With the sealer wired as at boot, a declared secret lands encrypted in the
// table and opens back; a setting merely named like one lands in clear.
func TestServerConfigRepo_SealsDeclaredSecretsOnly(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	key, err := secretbox.GenerateKey()
	require.NoError(t, err)
	ring, err := secretbox.NewKeyring([]secretbox.Key{key})
	require.NoError(t, err)
	box := keyringBox{ring}
	repo := postgres.NewServerConfigRepository(db).WithSecretSealer(appconfig.SecretSealer(box))

	require.NoError(t, repo.Set(ctx, "mediarequest.requester_ref_key", "0123abcd"))
	require.NoError(t, repo.Set(ctx, appconfig.KeySMTPPassword, "smtp-pass"))

	var raw string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM server_config WHERE key = $1`, "mediarequest.requester_ref_key").Scan(&raw))
	assert.Equal(t, "0123abcd", raw, "an undeclared *_key setting is stored in clear")
	e, err := repo.Get(ctx, "mediarequest.requester_ref_key")
	require.NoError(t, err)
	assert.Equal(t, "0123abcd", e.Value)

	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM server_config WHERE key = $1`, appconfig.KeySMTPPassword).Scan(&raw))
	assert.True(t, secretbox.IsSealed(raw), "a declared secret is stored encrypted")
	assert.NotContains(t, raw, "smtp-pass")
	// An ordinary read refuses it; OpenSecret reads it; a listing masks it.
	_, err = repo.Get(ctx, appconfig.KeySMTPPassword)
	require.ErrorIs(t, err, shared.ErrSecretRead)
	assert.Contains(t, err.Error(), "OpenSecret")
	plain, ok, err := appconfig.OpenSecret(ctx, repo, box, appconfig.KeySMTPPassword)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "smtp-pass", plain)
	entries, err := repo.List(ctx)
	require.NoError(t, err)
	for _, en := range entries {
		if en.Key == appconfig.KeySMTPPassword {
			assert.Equal(t, shared.SecretMask, en.Value)
		}
		if en.Key == "mediarequest.requester_ref_key" {
			assert.Equal(t, "0123abcd", en.Value)
		}
	}
}
