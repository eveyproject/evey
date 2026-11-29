package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPluginLanDestinationRepo_RoundTripUpsertDelete(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	seedUser(t, db, "u1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()

	_, err := repo.Get(ctx, "p1")
	require.ErrorIs(t, err, shared.ErrNotFound)

	at := time.Now().UTC().Truncate(time.Second)
	d := &plugin.LanDestination{
		PluginID: "p1", Scheme: "https", Host: "media.lan", Port: 8920,
		PinnedIP: "192.168.1.20", CertSHA256: "ab", InjectMode: plugin.LanInjectHeader,
		InjectName: "Authorization", InjectTemplate: `MediaBrowser Token="{key}"`,
		Secret: "s3cret-value", GrantedBy: "u1", GrantedAt: at,
	}
	require.NoError(t, repo.Upsert(ctx, d))
	got, err := repo.Get(ctx, "p1")
	require.NoError(t, err)
	assert.Equal(t, "https", got.Scheme)
	assert.Equal(t, "media.lan", got.Host)
	assert.Equal(t, 8920, got.Port)
	assert.Equal(t, "192.168.1.20", got.PinnedIP)
	assert.Equal(t, "Authorization", got.InjectName)
	assert.Equal(t, `MediaBrowser Token="{key}"`, got.InjectTemplate)
	assert.Equal(t, "s3cret-value", got.Secret)
	assert.Equal(t, "u1", got.GrantedBy)
	assert.True(t, got.GrantedAt.Equal(at))

	d.Host, d.PinnedIP, d.DynamicDNS, d.GrantedBy = "jellyfin", "", true, ""
	require.NoError(t, repo.Upsert(ctx, d))
	got, err = repo.Get(ctx, "p1")
	require.NoError(t, err)
	assert.Equal(t, "jellyfin", got.Host)
	assert.True(t, got.DynamicDNS)
	assert.Empty(t, got.PinnedIP)
	assert.Empty(t, got.GrantedBy)

	// An empty template is stored as the bare key.
	d.InjectTemplate = ""
	require.NoError(t, repo.Upsert(ctx, d))
	got, err = repo.Get(ctx, "p1")
	require.NoError(t, err)
	assert.Equal(t, plugin.LanInjectKeyPlaceholder, got.InjectTemplate)

	removed, err := repo.Delete(ctx, "p1")
	require.NoError(t, err)
	assert.True(t, removed)
	removed, err = repo.Delete(ctx, "p1")
	require.NoError(t, err)
	assert.False(t, removed)
	_, err = repo.Get(ctx, "p1")
	require.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginLanDestinationRepo_DeletingThePluginDeletesTheRow(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()
	require.NoError(t, repo.Upsert(ctx, &plugin.LanDestination{
		PluginID: "p1", Scheme: "http", Host: "10.0.0.2", Port: 8096, PinnedIP: "10.0.0.2",
		InjectMode: plugin.LanInjectNone, GrantedAt: time.Now(),
	}))
	_, err := db.Exec(`DELETE FROM plugins WHERE id = $1`, "p1")
	require.NoError(t, err)
	_, err = repo.Get(ctx, "p1")
	require.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginLanDestinationRepo_DeletingTheGranterKeepsTheRow(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	seedUser(t, db, "u1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()
	require.NoError(t, repo.Upsert(ctx, &plugin.LanDestination{
		PluginID: "p1", Scheme: "http", Host: "10.0.0.2", Port: 8096, PinnedIP: "10.0.0.2",
		InjectMode: plugin.LanInjectNone, GrantedBy: "u1", GrantedAt: time.Now(),
	}))
	_, err := db.Exec(`DELETE FROM users WHERE id = $1`, "u1")
	require.NoError(t, err)
	got, err := repo.Get(ctx, "p1")
	require.NoError(t, err)
	assert.Empty(t, got.GrantedBy)
}
