package postgres_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestPlugin(id string) *plugin.Plugin {
	return &plugin.Plugin{
		ID:           id,
		Name:         "plugin_" + id,
		Version:      "1.0.0",
		Description:  "Test plugin",
		Author:       "tester",
		Language:     "python",
		Capabilities: []string{"metadata"},
		Permissions:  []string{"read"},
		ConfigSchema: map[string]any{},
		Config:       map[string]any{},
		Enabled:      true,
		Status:       plugin.Stopped,
		ErrorMessage: "",
		InstalledAt:  time.Now().UTC().Truncate(time.Millisecond),
		UpdatedAt:    time.Now().UTC().Truncate(time.Millisecond),
	}
}

func TestPluginRepo_Create_GetByID(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl1")
	require.NoError(t, repo.Create(ctx, p))

	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, p.Name, got.Name)
	assert.Equal(t, p.Version, got.Version)
	assert.Equal(t, p.Capabilities, got.Capabilities)
}

func TestPluginRepo_GetByName(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl2")
	require.NoError(t, repo.Create(ctx, p))

	got, err := repo.GetByName(ctx, p.Name)
	require.NoError(t, err)
	assert.Equal(t, p.ID, got.ID)
}

func TestPluginRepo_List(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Create(ctx, newTestPlugin("pl3a")))
	require.NoError(t, repo.Create(ctx, newTestPlugin("pl3b")))

	list, err := repo.List(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(list), 2)
}

func TestPluginRepo_Update(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl4")
	require.NoError(t, repo.Create(ctx, p))

	p.Version = "2.0.0"
	p.Status = plugin.Running
	p.UpdatedAt = time.Now().UTC().Truncate(time.Millisecond)
	require.NoError(t, repo.Update(ctx, p))

	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", got.Version)
	assert.Equal(t, plugin.Running, got.Status)
}

func TestPluginRepo_Delete(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl5")
	require.NoError(t, repo.Create(ctx, p))
	require.NoError(t, repo.Delete(ctx, p.ID))

	_, err := repo.GetByID(ctx, p.ID)
	assert.Error(t, err)
}

func TestPluginRepo_Delete_NotFound(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	err := repo.Delete(context.Background(), "plugin-missing")
	assert.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginRepo_Update_NotFound(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	p := newTestPlugin("plugin-missing")
	err := repo.Update(context.Background(), p)
	assert.ErrorIs(t, err, shared.ErrNotFound)
}

func TestPluginRepo_Kind_Plugin(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl-kind-plugin")
	p.Kind = plugin.KindPlugin
	require.NoError(t, repo.Create(ctx, p))

	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, plugin.KindPlugin, got.Kind)
}

func TestPluginRepo_Kind_Theme(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl-kind-theme")
	p.Kind = plugin.KindTheme
	p.Language = "css"
	p.Entrypoint = ""
	p.Capabilities = []string{}
	p.Permissions = []string{}
	require.NoError(t, repo.Create(ctx, p))

	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, plugin.KindTheme, got.Kind)
}

func TestPluginRepo_Frontend_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pl-frontend")
	p.Kind = plugin.KindPlugin
	p.Frontend = []plugin.FrontModule{{Slot: "home.section", Src: "front.js"}}
	require.NoError(t, repo.Create(ctx, p))

	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, got.Frontend, 1)
	assert.Equal(t, "home.section", got.Frontend[0].Slot)
	assert.Equal(t, "front.js", got.Frontend[0].Src)
}

// TestPluginRepo_Kind_Backfill verifies the Go-level backfill that deduces
// Kind from Language when a row was written without a kind value
// (simulates rows that predate the DEFAULT constraint clean-up).
func TestPluginRepo_Kind_Backfill(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	insertMinimal := func(t *testing.T, db *sql.DB, id, language, kind string) {
		t.Helper()
		_, err := db.ExecContext(ctx, `
			INSERT INTO plugins (id, name, version, language, entrypoint, install_dir,
			                     capabilities, permissions, config_schema, config,
			                     enabled, status, installed_at, updated_at, kind)
			VALUES ($1, $2, '1.0.0', $3, '', '',
			        '[]', '[]', '{}', '{}',
			        true, 'stopped', NOW(), NOW(), $4)`,
			id, "plugin_"+id, language, kind)
		require.NoError(t, err)
	}

	// Row with kind='' (simulates pre-migration-cleanup row) and non-css language
	insertMinimal(t, db, "bl-plugin", "python", "")
	got, err := repo.GetByID(ctx, "bl-plugin")
	require.NoError(t, err)
	assert.Equal(t, plugin.KindPlugin, got.Kind)

	// Row with kind='' (simulates pre-migration-cleanup row) and css language
	insertMinimal(t, db, "bl-theme", "css", "")
	got, err = repo.GetByID(ctx, "bl-theme")
	require.NoError(t, err)
	assert.Equal(t, plugin.KindTheme, got.Kind)
}

// UpdateConfig writes the config column ONLY: a plugin calling SetConfig with
// a stale snapshot must not be able to restore a permission the admin just
// revoked through the wide Update.
func TestPluginRepo_UpdateConfig_TouchesOnlyConfig(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()
	p := newTestPlugin("plg-cfg")
	p.Permissions = []string{"read", "external_fetch"}
	require.NoError(t, repo.Create(ctx, p))

	// The admin revokes a permission.
	p.Permissions = []string{"read"}
	require.NoError(t, repo.Update(ctx, p))

	require.NoError(t, repo.UpdateConfig(ctx, "plg-cfg", map[string]any{"api_key": "k", "threshold": 3.5}))
	got, err := repo.GetByID(ctx, "plg-cfg")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"api_key": "k", "threshold": 3.5}, got.Config)
	assert.Equal(t, []string{"read"}, got.Permissions, "the revoked permission stays revoked")
	assert.True(t, got.Enabled)

	require.ErrorIs(t, repo.UpdateConfig(ctx, "plg-ghost", map[string]any{}), shared.ErrNotFound)
}

// SetConfigValue writes one key and keeps every other key as the row holds it,
// so a plugin's write never erases the admin's save that landed after the
// plugin read its config; the key bound holds in the same statement.
func TestPluginRepo_SetConfigValue_KeepsOtherKeys(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()
	p := newTestPlugin("plg-one")
	require.NoError(t, repo.Create(ctx, p))

	require.NoError(t, repo.UpdateConfig(ctx, "plg-one", map[string]any{"api_key": "admin", "n": 2.0}))
	require.NoError(t, repo.SetConfigValue(ctx, "plg-one", "cursor", "c1", 3))
	got, err := repo.GetByID(ctx, "plg-one")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"api_key": "admin", "n": 2.0, "cursor": "c1"}, got.Config)

	require.NoError(t, repo.SetConfigValue(ctx, "plg-one", "cursor", "c2", 3), "an existing key is rewritten at the bound")
	require.ErrorIs(t, repo.SetConfigValue(ctx, "plg-one", "more", "x", 3), plugin.ErrConfigFull)
	got, err = repo.GetByID(ctx, "plg-one")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"api_key": "admin", "n": 2.0, "cursor": "c2"}, got.Config)

	require.ErrorIs(t, repo.SetConfigValue(ctx, "plg-ghost", "k", "v", 3), shared.ErrNotFound)
}

// The security dashboard reads the analysis report, the cosign verdict and
// the egress allowlist back from their JSON columns; a plugin installed
// without any of them (nil pointers, no hosts) must read back the same way
// through both Create and Update, not as empty reports that look "verified".
func TestPluginRepo_SecurityColumns_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	bare := newTestPlugin("plsec-bare")
	require.NoError(t, repo.Create(ctx, bare))
	got, err := repo.GetByID(ctx, bare.ID)
	require.NoError(t, err)
	assert.Nil(t, got.AnalysisReport)
	assert.Nil(t, got.Signature)
	assert.Empty(t, got.ExternalFetch)
	assert.Empty(t, got.LanRoutes)

	full := newTestPlugin("plsec-full")
	full.SourceHash = "abc123"
	full.WebRoot = "web"
	full.ExternalFetch = []string{"api.example.test", "cdn.example.test"}
	full.LanRoutes = []string{"POST /api/v3/movie", "GET /api/v3/rootfolder"}
	full.AnalysisReport = &plugin.AnalysisReport{
		Safe: false, Issues: []string{"[HIGH] main.js:3 - eval (dynamic-eval)"}, Categories: []string{"dynamic-eval"}, FileCount: 4,
		URLs: []plugin.ExtractedURL{{URL: "https://api.example.test", File: "main.js", Line: 7, Type: "literal"}},
	}
	full.Signature = &plugin.SignatureStatus{Verified: true, VerifiedBy: "issuer@example.test"}
	require.NoError(t, repo.Create(ctx, full))
	got, err = repo.GetByID(ctx, full.ID)
	require.NoError(t, err)
	assert.Equal(t, "abc123", got.SourceHash)
	assert.Equal(t, "web", got.WebRoot)
	assert.Equal(t, full.ExternalFetch, got.ExternalFetch)
	assert.Equal(t, full.LanRoutes, got.LanRoutes)
	require.NotNil(t, got.AnalysisReport)
	assert.False(t, got.AnalysisReport.Safe)
	assert.Equal(t, full.AnalysisReport.Issues, got.AnalysisReport.Issues)
	assert.Equal(t, []string{"dynamic-eval"}, got.AnalysisReport.Categories)
	assert.Equal(t, 4, got.AnalysisReport.FileCount)
	assert.Equal(t, full.AnalysisReport.URLs, got.AnalysisReport.URLs)
	require.NotNil(t, got.Signature)
	assert.True(t, got.Signature.Verified)
	assert.Equal(t, "issuer@example.test", got.Signature.VerifiedBy)

	// A re-install (Update) that loses the signature clears it rather than
	// leaving the old verdict standing.
	got.Signature = nil
	got.ExternalFetch = nil
	got.LanRoutes = []string{"GET /api/v3/rootfolder"}
	got.AnalysisReport = &plugin.AnalysisReport{Safe: true, FileCount: 1}
	require.NoError(t, repo.Update(ctx, got))
	again, err := repo.GetByID(ctx, full.ID)
	require.NoError(t, err)
	assert.Nil(t, again.Signature)
	assert.Empty(t, again.ExternalFetch)
	assert.Equal(t, []string{"GET /api/v3/rootfolder"}, again.LanRoutes)
	require.NotNil(t, again.AnalysisReport)
	assert.True(t, again.AnalysisReport.Safe)
	assert.Empty(t, again.AnalysisReport.Issues)
}

// The pinned publisher key and the continuity verdict survive Create, Update
// and List; a plugin that never had a key reads back with empty strings (NULL
// columns), and Update clears a pin the new version no longer has.
func TestPluginRepo_PublisherKey_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	bare := newTestPlugin("plkey-bare")
	require.NoError(t, repo.Create(ctx, bare))
	got, err := repo.GetByID(ctx, bare.ID)
	require.NoError(t, err)
	assert.Empty(t, got.PublisherKeyFingerprint)
	assert.Empty(t, got.PublisherKeyPEM)

	signed := newTestPlugin("plkey-signed")
	signed.PublisherKeyFingerprint = "sha256:" + strings.Repeat("ab", 32)
	signed.PublisherKeyPEM = "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"
	signed.Signature = &plugin.SignatureStatus{
		Verified: true, VerifiedBy: signed.PublisherKeyFingerprint, KeyFingerprint: signed.PublisherKeyFingerprint,
		Publisher: "Acme", Trusted: true, Continuity: plugin.ContinuitySame, KeyPEM: "never persisted in the JSON",
	}
	require.NoError(t, repo.Create(ctx, signed))
	got, err = repo.GetByID(ctx, signed.ID)
	require.NoError(t, err)
	assert.Equal(t, signed.PublisherKeyFingerprint, got.PublisherKeyFingerprint)
	assert.Equal(t, signed.PublisherKeyPEM, got.PublisherKeyPEM)
	require.NotNil(t, got.Signature)
	assert.Equal(t, signed.PublisherKeyFingerprint, got.Signature.KeyFingerprint)
	assert.Equal(t, "Acme", got.Signature.Publisher)
	assert.True(t, got.Signature.Trusted)
	assert.Equal(t, plugin.ContinuitySame, got.Signature.Continuity)
	assert.Empty(t, got.Signature.KeyPEM, "the PEM lives in its own column, not in the signature JSON")

	list, err := repo.List(ctx)
	require.NoError(t, err)
	byID := map[string]*plugin.Plugin{}
	for _, p := range list {
		byID[p.ID] = p
	}
	assert.Equal(t, signed.PublisherKeyFingerprint, byName(byID, "plkey-signed").PublisherKeyFingerprint)
	assert.Empty(t, byName(byID, "plkey-bare").PublisherKeyFingerprint)

	got.PublisherKeyFingerprint, got.PublisherKeyPEM = "", ""
	require.NoError(t, repo.Update(ctx, got))
	again, err := repo.GetByID(ctx, signed.ID)
	require.NoError(t, err)
	assert.Empty(t, again.PublisherKeyFingerprint)
	assert.Empty(t, again.PublisherKeyPEM)
}

func byName(byID map[string]*plugin.Plugin, id string) *plugin.Plugin { return byID[id] }

func TestPluginRepo_DisplayName_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	bare := newTestPlugin("pldn-bare")
	require.NoError(t, repo.Create(ctx, bare))
	got, err := repo.GetByID(ctx, bare.ID)
	require.NoError(t, err)
	assert.Empty(t, got.DisplayName, "a manifest without display_name reads back empty")

	named := newTestPlugin("pldn-named")
	named.DisplayName = plugin.DisplayName{"en": "Dark Blue", "fr": "Bleu sombre"}
	require.NoError(t, repo.Create(ctx, named))
	got, err = repo.GetByID(ctx, named.ID)
	require.NoError(t, err)
	assert.Equal(t, named.DisplayName, got.DisplayName)

	got.DisplayName = plugin.DisplayName{"en": "Navy"}
	require.NoError(t, repo.Update(ctx, got))
	list, err := repo.List(ctx)
	require.NoError(t, err)
	for _, p := range list {
		if p.ID == named.ID {
			assert.Equal(t, plugin.DisplayName{"en": "Navy"}, p.DisplayName, "an update replaces the whole map")
		}
	}
}

func TestPluginRepo_UpdateFollow_SurvivesAFullUpdate(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("plupd")
	p.AutoUpdate = true
	require.NoError(t, repo.Create(ctx, p))
	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, got.UpdateSource)
	assert.True(t, got.AutoUpdate)
	assert.True(t, got.UpdateState.CheckedAt.IsZero())

	require.NoError(t, repo.SetUpdateFollow(ctx, p.ID, "https://github.com/acme/thing", 42, false))
	state := plugin.UpdateState{CheckedAt: time.Now().UTC().Truncate(time.Second), LatestVersion: "1.0.1",
		Outcome: plugin.UpdateHeld, Reason: "new entries requested: permission:network", Notified: "1.0.1/held"}
	require.NoError(t, repo.SetUpdateState(ctx, p.ID, state))

	// An upgrade rewrites the row from the new manifest, whose record carries
	// the defaults: the admin's choice and the last check must survive it.
	upgraded := newTestPlugin("plupd")
	upgraded.Version = "2.0.0"
	upgraded.AutoUpdate = true
	require.NoError(t, repo.Update(ctx, upgraded))

	for _, read := range []func() (*plugin.Plugin, error){
		func() (*plugin.Plugin, error) { return repo.GetByID(ctx, p.ID) },
		func() (*plugin.Plugin, error) {
			list, listErr := repo.List(ctx)
			if listErr != nil {
				return nil, listErr
			}
			for _, x := range list {
				if x.ID == p.ID {
					return x, nil
				}
			}
			return nil, shared.ErrNotFound
		},
	} {
		got, err = read()
		require.NoError(t, err)
		assert.Equal(t, "2.0.0", got.Version)
		assert.Equal(t, "https://github.com/acme/thing", got.UpdateSource)
		assert.Equal(t, int64(42), got.UpdateSourceID, "the repository's permanent id survives the upgrade")
		assert.False(t, got.AutoUpdate, "the admin turned automatic updates off; an upgrade does not turn them back on")
		assert.Equal(t, state, got.UpdateState)
	}

	require.ErrorIs(t, repo.SetUpdateFollow(ctx, "nope", "", 0, true), shared.ErrNotFound)
	require.ErrorIs(t, repo.SetUpdateState(ctx, "nope", plugin.UpdateState{}), shared.ErrNotFound)
}

// The author's preferred UI mode follows the manifest through Create and
// Update; the admin's choice is written by SetUIMode alone and survives an
// upgrade, which rewrites the row from a record that carries none.
func TestPluginRepo_UIMode_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	p := newTestPlugin("pluimode")
	p.PreferredUI = plugin.UIModeWebview
	require.NoError(t, repo.Create(ctx, p))
	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, plugin.UIModeWebview, got.PreferredUI)
	assert.Empty(t, got.UIMode)

	require.NoError(t, repo.SetUIMode(ctx, p.ID, plugin.UIModeNative))

	upgraded := newTestPlugin("pluimode")
	upgraded.Version = "2.0.0"
	upgraded.PreferredUI = plugin.UIModeNative
	upgraded.UIMode = plugin.UIModeWebview
	require.NoError(t, repo.Update(ctx, upgraded))

	got, err = repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", got.Version)
	assert.Equal(t, plugin.UIModeNative, got.PreferredUI, "the new manifest's preference replaces the old one")
	assert.Equal(t, plugin.UIModeNative, got.UIMode, "the admin's choice survives the upgrade, whatever the record carries")

	all, err := repo.List(ctx)
	require.NoError(t, err)
	for _, listed := range all {
		if listed.ID == p.ID {
			assert.Equal(t, plugin.UIModeNative, listed.UIMode)
			assert.Equal(t, plugin.UIModeNative, listed.PreferredUI)
		}
	}

	require.NoError(t, repo.SetUIMode(ctx, p.ID, ""))
	got, err = repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, got.UIMode)

	require.ErrorIs(t, repo.SetUIMode(ctx, "nope", plugin.UIModeNative), shared.ErrNotFound)
}

// The slots a plugin fills with a server-driven UI surface survive Create,
// List and Update; a plugin that declares none reads back with none.
func TestPluginRepo_SduiSurfaces_RoundTrip(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo := postgres.NewPluginRepository(db)
	ctx := context.Background()

	bare := newTestPlugin("plsdui-bare")
	require.NoError(t, repo.Create(ctx, bare))
	got, err := repo.GetByID(ctx, bare.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Sdui)

	native := newTestPlugin("plsdui-native")
	native.Sdui = []plugin.SduiSurface{{Slot: "home.section"}, {Slot: "media.detail.sidebar"}}
	require.NoError(t, repo.Create(ctx, native))
	got, err = repo.GetByID(ctx, native.ID)
	require.NoError(t, err)
	assert.Equal(t, native.Sdui, got.Sdui)

	all, err := repo.List(ctx)
	require.NoError(t, err)
	listed := map[string][]plugin.SduiSurface{}
	for _, p := range all {
		listed[p.ID] = p.Sdui
	}
	assert.Equal(t, native.Sdui, listed[native.ID])
	assert.Empty(t, listed[bare.ID])

	// An update that drops a surface drops it from the row.
	got.Sdui = []plugin.SduiSurface{{Slot: "home.section"}}
	require.NoError(t, repo.Update(ctx, got))
	again, err := repo.GetByID(ctx, native.ID)
	require.NoError(t, err)
	assert.Equal(t, []plugin.SduiSurface{{Slot: "home.section"}}, again.Sdui)

	again.Sdui = nil
	require.NoError(t, repo.Update(ctx, again))
	cleared, err := repo.GetByID(ctx, native.ID)
	require.NoError(t, err)
	assert.Empty(t, cleared.Sdui)
}
