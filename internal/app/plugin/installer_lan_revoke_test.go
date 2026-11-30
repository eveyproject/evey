package plugin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// lanRowRepo holds at most one source per plugin, keyed by plugin id.
type lanRowRepo struct {
	rows      map[string]plugindomain.LanDestination
	deleteErr error
}

func (r *lanRowRepo) List(_ context.Context, pluginID string) ([]*plugindomain.LanDestination, error) {
	d, ok := r.rows[pluginID]
	if !ok {
		return nil, nil
	}
	return []*plugindomain.LanDestination{&d}, nil
}

func (r *lanRowRepo) Get(_ context.Context, pluginID, sourceID string) (*plugindomain.LanDestination, error) {
	d, ok := r.rows[pluginID]
	if !ok || d.SourceID != sourceID {
		return nil, shared.ErrNotFound
	}
	return &d, nil
}

func (r *lanRowRepo) Upsert(_ context.Context, d *plugindomain.LanDestination) error {
	r.rows[d.PluginID] = *d
	return nil
}

func (r *lanRowRepo) Delete(_ context.Context, pluginID, sourceID string) (bool, error) {
	if r.deleteErr != nil {
		return false, r.deleteErr
	}
	d, ok := r.rows[pluginID]
	if !ok || d.SourceID != sourceID {
		return false, nil
	}
	delete(r.rows, pluginID)
	return true, nil
}

type lanRevokeFixture struct {
	svc     *appplugin.InstallerService
	repo    *plgfakes.FakePluginRepository
	parser  *plgfakes.FakeManifestParser
	lanRows *lanRowRepo
	audited []string
	id      string
}

func newLanRevokeFixture(t *testing.T, perms []string) *lanRevokeFixture {
	t.Helper()
	f := &lanRevokeFixture{
		repo:    plgfakes.NewFakePluginRepository(),
		parser:  plgfakes.NewFakeManifestParser(),
		lanRows: &lanRowRepo{rows: map[string]plugindomain.LanDestination{}},
	}
	lan := appplugin.NewLanDestinationService(f.repo, f.lanRows,
		appplugin.LanWithAutoRevokeHook(func(_ context.Context, d *plugindomain.LanDestination, reason string) {
			f.audited = append(f.audited, d.Host+" | "+reason)
		}))
	f.svc = appplugin.NewInstallerService(f.repo, plgfakes.NewFakePluginRunner(), f.parser, sharedfakes.NewFakeEventBus(),
		appplugin.InstallerWithInstaller(plgfakes.NewFakePluginInstaller()),
		appplugin.InstallerWithAnalyzer(plgfakes.NewFakePluginAnalyzer()),
		appplugin.InstallerWithPluginDir("/tmp/test-plugins"),
		appplugin.InstallerWithFileSystem(plgfakes.NewFakePluginFileSystem()),
		appplugin.InstallerWithHTTPClient(loopbackHTTPS()),
		appplugin.InstallerWithLanGrantRevoker(lan),
	)
	m := goManifestVersioned("lanplug", "1.0.0")
	m.Permissions = perms
	f.parser.Result = m
	v1, err := f.svc.InstallPlugin(context.Background(), tmpZip(t, "v1"))
	require.NoError(t, err)
	f.id = v1.ID
	f.lanRows.rows[f.id] = plugindomain.LanDestination{PluginID: f.id, SourceID: "src-1", Label: "Media", Scheme: "http", Host: "media.lan", Port: 8096, PinnedIP: "192.168.1.20", InjectMode: "none", GrantedAt: time.Now()}
	return f
}

func (f *lanRevokeFixture) upgrade(t *testing.T, ctx context.Context, version string, perms []string) error {
	t.Helper()
	m := goManifestVersioned("lanplug", version)
	m.Permissions = perms
	f.parser.Result = m
	_, err := f.svc.InstallPlugin(ctx, tmpZip(t, version))
	return err
}

func TestInstallerUpgrade_SamePermissionsKeepTheLanGrant(t *testing.T) {
	f := newLanRevokeFixture(t, []string{"network.lan", "api.library"})
	require.NoError(t, f.upgrade(t, context.Background(), "1.1.0", []string{"api.library", "network.lan"}))
	assert.Contains(t, f.lanRows.rows, f.id)
	assert.Empty(t, f.audited)
}

func TestInstallerUpgrade_RemovedPermissionDropsTheLanGrant(t *testing.T) {
	f := newLanRevokeFixture(t, []string{"network.lan", "api.library"})
	require.NoError(t, f.upgrade(t, context.Background(), "1.1.0", []string{"network.lan"}))
	assert.NotContains(t, f.lanRows.rows, f.id)
	require.Len(t, f.audited, 1)
	assert.Contains(t, f.audited[0], "media.lan")
	assert.Contains(t, f.audited[0], "from 1.0.0 to 1.1.0")
}

func TestInstallerUpgrade_AddedPermissionDropsTheLanGrant(t *testing.T) {
	f := newLanRevokeFixture(t, []string{"network.lan"})
	ctx := appplugin.WithAllowPermissionEscalation(context.Background())
	require.NoError(t, f.upgrade(t, ctx, "2.0.0", []string{"network.lan", "media.files"}))
	assert.NotContains(t, f.lanRows.rows, f.id)
	require.Len(t, f.audited, 1)
}

// The grant cannot be dropped: the upgrade stops, the old version stays.
func TestInstallerUpgrade_LanRevokeFailureAbortsTheUpgrade(t *testing.T) {
	f := newLanRevokeFixture(t, []string{"network.lan", "api.library"})
	f.lanRows.deleteErr = errors.New("db down")
	require.Error(t, f.upgrade(t, context.Background(), "1.1.0", []string{"network.lan"}))
	got, err := f.repo.GetByID(context.Background(), f.id)
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", got.Version)
}
