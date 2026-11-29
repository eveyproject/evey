package plugin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// Against the real plugins table: the row an update writes holds the field it
// made secret sealed, and a refused update leaves the row as it was.
func TestUpdate_SealsFieldMadeSecret_Postgres(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo := postgres.NewPluginRepository(db)
	box := updateTestBox(t)
	noKey := appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	parser := plgfakes.NewFakeManifestParser()
	installer := func(b shared.SecretBox) *appplugin.InstallerService {
		return appplugin.NewInstallerService(repo, plgfakes.NewFakePluginRunner(), parser, sharedfakes.NewFakeEventBus(),
			appplugin.InstallerWithInstaller(plgfakes.NewFakePluginInstaller()),
			appplugin.InstallerWithAnalyzer(plgfakes.NewFakePluginAnalyzer()),
			appplugin.InstallerWithPluginDir(t.TempDir()),
			appplugin.InstallerWithFileSystem(plgfakes.NewFakePluginFileSystem()),
			appplugin.InstallerWithSecretBox(b),
		)
	}

	v1 := goManifestVersioned("pg-secret-update", "1.0.0")
	v1.ConfigSchema = map[string]any{"token": map[string]any{"type": "string"}}
	parser.Result = v1
	p, err := installer(box).InstallPlugin(ctx, tmpZip(t, "v1"))
	require.NoError(t, err)
	require.NoError(t, repo.UpdateConfig(ctx, p.ID, map[string]any{"token": "tok-1"}))

	v2 := goManifestVersioned("pg-secret-update", "2.0.0")
	v2.ConfigSchema = map[string]any{"token": map[string]any{"type": "password"}}
	parser.Result = v2

	_, err = installer(noKey).InstallPlugin(ctx, tmpZip(t, "v2"))
	require.ErrorIs(t, err, shared.ErrSecretKeyUnavailable)
	row, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", row.Version)
	assert.Equal(t, "tok-1", row.Config["token"])

	_, err = installer(box).InstallPlugin(ctx, tmpZip(t, "v2"))
	require.NoError(t, err)
	row, err = repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", row.Version)
	token, _ := row.Config["token"].(string)
	require.True(t, secretbox.IsSealed(token), "stored %q", token)
	plain, ok := plugindomain.OpenConfigValue(box, p.ID, "token", token)
	assert.True(t, ok)
	assert.Equal(t, "tok-1", plain)
}
