package plugin_test

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// A plugin written for a later Evey: a key, a permission and a capability
// this server does not know, and a min_evey_version above it.
const laterEveyManifest = `name: later-plugin
kind: plugin
version: "2.0.0"
language: go
entrypoint: ./plugin
min_evey_version: "9.0.0"
future_key: true
permissions: [future.permission]
capabilities: [future.capability]
`

const currentManifest = `name: later-plugin
kind: plugin
version: "1.0.0"
language: go
entrypoint: ./plugin
`

const wantRefusal = "later-plugin needs Evey 9.0.0 or later, this server is 0.1.18"

func manifestZip(t *testing.T, manifest string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.zip")
	f, err := os.Create(path)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	w, err := zw.Create("plugin.yaml")
	require.NoError(t, err)
	_, err = w.Write([]byte(manifest))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())
	return path
}

// assertCleanRefusal: the refusal names the version, and nothing of a parse
// error or of the names this server does not know.
func assertCleanRefusal(t *testing.T, err error, what string) {
	t.Helper()
	require.ErrorIs(t, err, appplugin.ErrServerTooOld, what)
	require.NotErrorIs(t, err, appplugin.ErrInvalidManifest, what)
	assert.Contains(t, err.Error(), wantRefusal, what)
	for _, w := range []string{"parse", "unknown", "future"} {
		assert.NotContains(t, err.Error(), w, what)
	}
}

func realParserInstaller(t *testing.T) (*appplugin.InstallerService, *plgfakes.FakePluginRepository) {
	t.Helper()
	plugins := plgfakes.NewFakePluginRepository()
	svc := appplugin.NewInstallerService(plugins, plgfakes.NewFakePluginRunner(),
		pluginrunner.NewManifestParser().WithServerVersion("0.1.18"), sharedfakes.NewFakeEventBus(),
		appplugin.InstallerWithInstaller(plgfakes.NewFakePluginInstaller()),
		appplugin.InstallerWithAnalyzer(plgfakes.NewFakePluginAnalyzer()),
		appplugin.InstallerWithPluginDir(t.TempDir()),
		appplugin.InstallerWithFileSystem(plgfakes.NewFakePluginFileSystem()),
		appplugin.InstallerWithServerVersion("0.1.18"),
	)
	return svc, plugins
}

// Install, its preview, an update's preview and its apply all give the same
// clear refusal, never a parse error.
func TestMinEveyVersion_RefusedCleanlyWhereverAManifestIsRead(t *testing.T) {
	ctx := context.Background()
	svc, _ := realParserInstaller(t)
	later := manifestZip(t, laterEveyManifest)

	_, err := svc.InstallPlugin(ctx, later)
	assertCleanRefusal(t, err, "install")
	_, err = svc.PreviewPlugin(ctx, later)
	assertCleanRefusal(t, err, "install preview")

	installed, err := svc.InstallPlugin(ctx, manifestZip(t, currentManifest))
	require.NoError(t, err)
	_, err = svc.PreviewUpdate(ctx, installed.ID, later)
	assertCleanRefusal(t, err, "update preview")
	data, err := os.ReadFile(later)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	_, err = svc.ApplyUpdate(ctx, installed.ID, later, hex.EncodeToString(sum[:]), false)
	assertCleanRefusal(t, err, "update apply")
}

// The update check (the releases a plugin follows) holds such a release
// with the same words, instead of failing on a parse error.
func TestMinEveyVersion_AutoUpdateHoldsWithTheRefusal(t *testing.T) {
	_, perr := pluginrunner.NewManifestParser().WithServerVersion("0.1.18").Parse(manifestZip(t, laterEveyManifest))
	require.ErrorIs(t, perr, plugindomain.ErrServerTooOld)

	rig := newAutoRig(t, "warn")
	p := rig.installFromRepo(t, &rig.key)
	rig.publish(t, goManifestVersioned("thing", "1.1.0"), rig.signed(t, "v110"))
	rig.parser.Result, rig.parser.Err = nil, perr // what the real parser answers
	st := rig.check(t, p.ID)

	assert.Equal(t, plugindomain.UpdateHeld, st.Outcome)
	assert.Contains(t, st.Reason, wantRefusal)
	assert.NotContains(t, st.Reason, "parse")
	assert.Equal(t, "1.0.0", rig.stored(t, p.ID).Version)
}

// A plugin already installed whose manifest needs a later Evey (the server
// was rolled back) is not started at boot, and its card says why.
func TestMinEveyVersion_InstalledPluginNotStartedOnAnOlderServer(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(laterEveyManifest), 0o600))
	plugins := plgfakes.NewFakePluginRepository()
	runner := plgfakes.NewFakePluginRunner()
	svc := appplugin.NewRuntimeService(plugins, plgfakes.NewFakePluginRuntimeRepository(), runner,
		pluginrunner.NewManifestParser().WithServerVersion("0.1.18"), sharedfakes.NewFakeEventBus())
	require.NoError(t, plugins.Create(ctx, &plugindomain.Plugin{
		ID: "plg-later", Name: "later-plugin", Language: "go", Entrypoint: "./plugin",
		Status: plugindomain.Running, Enabled: true, InstallDir: dir,
	}))

	svc.AutoStartPlugins(ctx)

	running, _ := runner.Health(ctx, "plg-later")
	assert.False(t, running, "started on a server older than its min_evey_version")
	p, err := plugins.GetByID(ctx, "plg-later")
	require.NoError(t, err)
	assert.Equal(t, plugindomain.Error, p.Status)
	assert.Contains(t, p.ErrorMessage, wantRefusal)

	// On a recent enough server the same plugin starts.
	svc = appplugin.NewRuntimeService(plugins, plgfakes.NewFakePluginRuntimeRepository(), runner,
		pluginrunner.NewManifestParser().WithServerVersion("9.0.0"), sharedfakes.NewFakeEventBus())
	svc.AutoStartPlugins(ctx)
	running, _ = runner.Health(ctx, "plg-later")
	assert.True(t, running)
}
