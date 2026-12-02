package postgres_test

import (
	"context"
	"errors"
	"github.com/eveyproject/evey/internal/domain/shared"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every writer of server_config goes through the sealer, and a refusal
// stores nothing.
func TestServerConfigRepo_SealerOnEveryWrite(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	refuse := errors.New("no key")
	repo := postgres.NewServerConfigRepository(db).WithSecretSealer(func(key, value string) (string, error) {
		if key == "smtp.password" {
			return "", refuse
		}
		return "sealed(" + value + ")", nil
	})
	require.NoError(t, repo.Set(ctx, "api.tmdb_key", "k"))
	e, err := repo.GetSealedSecret(ctx, "api.tmdb_key")
	require.NoError(t, err)
	assert.Equal(t, "sealed(k)", e.Value)
	require.ErrorIs(t, repo.Set(ctx, "smtp.password", "pw"), refuse)
	_, err = repo.GetSealedSecret(ctx, "smtp.password")
	require.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginLanDestinationRepo_ListAndSetSecret(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()
	d := &plugin.LanDestination{PluginID: "p1", SourceID: "src-a", Label: "Media", Scheme: "http", Host: "media.lan", Port: 8096, PinnedIP: "192.168.1.20",
		InjectMode: plugin.LanInjectHeader, InjectName: "X-Api-Key", Secret: "clear", GrantedAt: time.Now().UTC().Truncate(time.Second)}
	require.NoError(t, repo.Upsert(ctx, d))

	got, err := repo.ListSecrets(ctx)
	require.NoError(t, err)
	assert.Equal(t, []plugin.LanStoredSecret{{PluginID: "p1", SourceID: "src-a", Label: "Media", Secret: "clear"}}, got)

	require.NoError(t, repo.SetSecret(ctx, "p1", "src-a", "evey:enc:v1:abcd:xyz"))
	back, err := repo.Get(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Equal(t, "evey:enc:v1:abcd:xyz", back.Secret)
	assert.Equal(t, "media.lan", back.Host, "SetSecret must touch the key alone")
	assert.True(t, back.GrantedAt.Equal(d.GrantedAt))
}
