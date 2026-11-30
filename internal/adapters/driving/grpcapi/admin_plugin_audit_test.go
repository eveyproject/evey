package grpcapi

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	activityfakes "github.com/eveyproject/evey/internal/domain/activity/fakes"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
)

func newAuditedPluginHandler(t *testing.T) (*adminPluginHandler, *activityfakes.FakeAuditLogRepository, *pluginfakes.FakeManifestParser) {
	t.Helper()
	h, repo := newSecretConfigHandler(t)
	audit := activityfakes.NewFakeAuditLogRepository()
	h.activitySvc = appactivity.NewCommandService(activityfakes.NewFakeLoginHistoryRepository(), activityfakes.NewFakeServerMetricRepository(), audit, sharedfakes.NewFakeEventBus())
	h.translator = eveyi18n.NewEmpty()
	parser := pluginfakes.NewFakeManifestParser()
	h.pluginInstaller = appplugin.NewInstallerService(repo, pluginfakes.NewFakePluginRunner(), parser, sharedfakes.NewFakeEventBus(),
		appplugin.InstallerWithInstaller(pluginfakes.NewFakePluginInstaller()),
		appplugin.InstallerWithAnalyzer(pluginfakes.NewFakePluginAnalyzer()),
		appplugin.InstallerWithPluginDir(t.TempDir()),
		appplugin.InstallerWithFileSystem(pluginfakes.NewFakePluginFileSystem()),
		appplugin.InstallerWithHTTPClient(loopbackHTTPS()))
	return h, audit, parser
}

func TestUpdatePluginConfig_AuditsChangedKeysNeverValues(t *testing.T) {
	h, audit, _ := newAuditedPluginHandler(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	_, err := h.UpdatePluginConfig(ctx, &eveyv1.UpdatePluginConfigRequest{
		PluginId: "plg-sec",
		Values:   map[string]string{"api_key": "brand-new-key", "region": "eu", "empty_secret": ""},
	})
	require.NoError(t, err)
	got := auditEntries(t, audit, "update_plugin_config")
	require.Len(t, got, 1)
	assert.Equal(t, []string{"api_key"}, got[0].Details["keys"])
	b, _ := json.Marshal(got[0])
	assert.NotContains(t, string(b), "brand-new-key")
	assert.NotContains(t, string(b), "real-key")
	assert.Equal(t, "adm-1", string(got[0].UserID))
}

func TestPluginLifecycle_IsAudited(t *testing.T) {
	h, audit, parser := newAuditedPluginHandler(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)

	parser.Result = &plugindomain.PluginManifest{Name: "audited", Version: "1.0.0", Kind: plugindomain.KindPlugin, Language: "go", Entrypoint: "./p",
		Permissions: []string{plugindomain.PermissionNetworkLAN}}
	p, err := h.InstallPlugin(ctx, &eveyv1.InstallPluginRequest{Source: servedZip(t, "zip") + "?token=hidden"})
	require.NoError(t, err)
	got := auditEntries(t, audit, "install_plugin")
	require.Len(t, got, 1)
	assert.Equal(t, "audited", got[0].Details["name"])
	assert.NotContains(t, got[0].Details["source"], "hidden")

	_, err = h.DisablePlugin(ctx, &eveyv1.DisablePluginRequest{Id: p.Id})
	require.NoError(t, err)
	assert.Len(t, auditEntries(t, audit, "disable_plugin"), 1)
	_, err = h.EnablePlugin(ctx, &eveyv1.EnablePluginRequest{Id: p.Id})
	require.NoError(t, err)
	assert.Len(t, auditEntries(t, audit, "enable_plugin"), 1)

	_, err = h.UninstallPlugin(ctx, &eveyv1.UninstallPluginRequest{Id: p.Id})
	require.NoError(t, err)
	got = auditEntries(t, audit, "uninstall_plugin")
	require.Len(t, got, 1)
	require.NotNil(t, got[0].ResourceID)
	assert.Equal(t, p.Id, *got[0].ResourceID)

	// A refused act records nothing.
	_, err = h.UninstallPlugin(ctx, &eveyv1.UninstallPluginRequest{Id: "plg-missing"})
	require.Error(t, err)
	assert.Len(t, auditEntries(t, audit, "uninstall_plugin"), 1)
}
