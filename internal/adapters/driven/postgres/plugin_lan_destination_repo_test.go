package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/app/historyimport"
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

	_, err := repo.Get(ctx, "p1", "src-a")
	require.ErrorIs(t, err, shared.ErrNotFound)

	at := time.Now().UTC().Truncate(time.Second)
	d := &plugin.LanDestination{
		PluginID: "p1", SourceID: "src-a", Label: "Living room", ServerKind: "jellyfin",
		Scheme: "https", Host: "media.lan", Port: 8920,
		PinnedIP: "192.168.1.20", CertSHA256: "ab", InjectMode: plugin.LanInjectHeader,
		InjectName: "Authorization", InjectTemplate: `MediaBrowser Token="{key}"`,
		Secret: "s3cret-value", GrantedBy: "u1", GrantedAt: at,
	}
	require.NoError(t, repo.Upsert(ctx, d))
	got, err := repo.Get(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Equal(t, "src-a", got.SourceID)
	assert.Equal(t, "Living room", got.Label)
	assert.Equal(t, "jellyfin", got.ServerKind)
	assert.Equal(t, "https", got.Scheme)
	assert.Equal(t, "media.lan", got.Host)
	assert.Equal(t, 8920, got.Port)
	assert.Equal(t, "192.168.1.20", got.PinnedIP)
	assert.Equal(t, "Authorization", got.InjectName)
	assert.Equal(t, `MediaBrowser Token="{key}"`, got.InjectTemplate)
	assert.Equal(t, "s3cret-value", got.Secret)
	assert.Equal(t, "u1", got.GrantedBy)
	assert.True(t, got.GrantedAt.Equal(at))
	assert.Empty(t, got.BasePath, "no base path is the root")

	d.Host, d.PinnedIP, d.DynamicDNS, d.GrantedBy, d.BasePath = "jellyfin", "", true, "", "/radarr"
	require.NoError(t, repo.Upsert(ctx, d))
	got, err = repo.Get(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Equal(t, "jellyfin", got.Host)
	assert.True(t, got.DynamicDNS)
	assert.Empty(t, got.PinnedIP)
	assert.Empty(t, got.GrantedBy)
	assert.Equal(t, "/radarr", got.BasePath)

	// An empty template is stored as the bare key.
	d.InjectTemplate = ""
	require.NoError(t, repo.Upsert(ctx, d))
	got, err = repo.Get(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Equal(t, plugin.LanInjectKeyPlaceholder, got.InjectTemplate)

	removed, err := repo.Delete(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.True(t, removed)
	removed, err = repo.Delete(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.False(t, removed)
	_, err = repo.Get(ctx, "p1", "src-a")
	require.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginLanDestinationRepo_DeletingThePluginDeletesTheRow(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()
	require.NoError(t, repo.Upsert(ctx, &plugin.LanDestination{
		PluginID: "p1", SourceID: "src-a", Label: "Media", Scheme: "http", Host: "10.0.0.2", Port: 8096, PinnedIP: "10.0.0.2",
		InjectMode: plugin.LanInjectNone, GrantedAt: time.Now(),
	}))
	_, err := db.Exec(`DELETE FROM plugins WHERE id = $1`, "p1")
	require.NoError(t, err)
	_, err = repo.Get(ctx, "p1", "src-a")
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
		PluginID: "p1", SourceID: "src-a", Label: "Media", Scheme: "http", Host: "10.0.0.2", Port: 8096, PinnedIP: "10.0.0.2",
		InjectMode: plugin.LanInjectNone, GrantedBy: "u1", GrantedAt: time.Now(),
	}))
	_, err := db.Exec(`DELETE FROM users WHERE id = $1`, "u1")
	require.NoError(t, err)
	got, err := repo.Get(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Empty(t, got.GrantedBy)
}

func lanRow(pluginID, sourceID, label string) *plugin.LanDestination {
	return &plugin.LanDestination{
		PluginID: pluginID, SourceID: sourceID, Label: label, Scheme: "http", Host: "10.0.0.2", Port: 8096,
		PinnedIP: "10.0.0.2", InjectMode: plugin.LanInjectNone, GrantedAt: time.Now(),
	}
}

func TestPluginLanDestinationRepo_SeveralSourcesPerPlugin(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	seedPlugin(t, db, "p2")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()

	empty, err := repo.List(ctx, "p1")
	require.NoError(t, err)
	assert.Empty(t, empty)
	require.NoError(t, repo.Upsert(ctx, lanRow("p1", "src-b", "Living room")))
	require.NoError(t, repo.Upsert(ctx, lanRow("p1", "src-a", "home")))
	// The same label on another plugin is fine.
	require.NoError(t, repo.Upsert(ctx, lanRow("p2", "src-a", "Home")))

	list, err := repo.List(ctx, "p1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"home", "Living room"}, []string{list[0].Label, list[1].Label}, "by label, whatever the case")

	// The label is unique per plugin whatever the case.
	err = repo.Upsert(ctx, lanRow("p1", "src-c", "HOME"))
	require.ErrorIs(t, err, plugin.ErrLanLabelTaken)

	// The server kind and the label lengths are checked by the table too.
	bad := lanRow("p1", "src-d", "Other")
	bad.ServerKind = "Jelly Fin"
	require.Error(t, repo.Upsert(ctx, bad))

	removed, err := repo.Delete(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.True(t, removed)
	_, err = repo.Get(ctx, "p2", "src-a")
	require.NoError(t, err, "another plugin's source of the same id stays")
	list, err = repo.List(ctx, "p1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "src-b", list[0].SourceID)
}

func TestPluginLanDestinationRepo_SecretsPerSource(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	ctx := context.Background()
	a, b := lanRow("p1", "src-a", "A"), lanRow("p1", "src-b", "B")
	a.Secret, b.Secret = "key-a", "key-b"
	require.NoError(t, repo.Upsert(ctx, a))
	require.NoError(t, repo.Upsert(ctx, b))
	require.NoError(t, repo.SetSecret(ctx, "p1", "src-b", "key-b2"))
	got, err := repo.ListSecrets(ctx)
	require.NoError(t, err)
	assert.Equal(t, []plugin.LanStoredSecret{
		{PluginID: "p1", SourceID: "src-a", Label: "A", Secret: "key-a"},
		{PluginID: "p1", SourceID: "src-b", Label: "B", Secret: "key-b2"},
	}, got)
}

// Revoking a source takes its mapping and report with it, not those of the
// plugin's other sources.
func TestPluginLanDestinationRepo_RevokeCascadesToMappingAndReport(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	seedPlugin(t, db, "p1")
	seedUser(t, db, "u1")
	seedProfile(t, db, "pr1", "u1")
	repo := postgres.NewPluginLanDestinationRepository(db)
	hist := postgres.NewHistoryImportRepository(db)
	ctx := context.Background()
	require.NoError(t, repo.Upsert(ctx, lanRow("p1", "src-a", "A")))
	require.NoError(t, repo.Upsert(ctx, lanRow("p1", "src-b", "B")))
	entry := []historyimport.MappingEntry{{SourceUserID: "s1", SourceUserName: "One", UserID: "u1", ProfileID: "pr1"}}
	rep := historyimport.Report{StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC()}
	for _, sid := range []string{"src-a", "src-b"} {
		require.NoError(t, hist.ReplaceMapping(ctx, "p1", sid, entry))
		require.NoError(t, hist.SaveReport(ctx, "p1", sid, rep))
	}
	// A mapping or report for a source that does not exist is refused.
	require.Error(t, hist.ReplaceMapping(ctx, "p1", "src-gone", entry))
	require.Error(t, hist.SaveReport(ctx, "p1", "src-gone", rep))

	_, err := repo.Delete(ctx, "p1", "src-a")
	require.NoError(t, err)
	m, err := hist.ListMapping(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Empty(t, m)
	r, err := hist.GetReport(ctx, "p1", "src-a")
	require.NoError(t, err)
	assert.Nil(t, r)
	m, err = hist.ListMapping(ctx, "p1", "src-b")
	require.NoError(t, err)
	assert.Len(t, m, 1)
	r, err = hist.GetReport(ctx, "p1", "src-b")
	require.NoError(t, err)
	assert.NotNil(t, r)
}
