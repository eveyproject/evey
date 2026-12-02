package grpcapi

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	activityfakes "github.com/eveyproject/evey/internal/domain/activity/fakes"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/domain/user"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
)

const lanTestSecret = "very-secret-api-key"

// memLanRows keys its rows by "plugin/source".
type memLanRows struct {
	rows map[string]plugindomain.LanDestination
}

func (m *memLanRows) List(_ context.Context, pluginID string) ([]*plugindomain.LanDestination, error) {
	var out []*plugindomain.LanDestination
	for _, d := range m.rows {
		if d.PluginID == pluginID {
			out = append(out, &d)
		}
	}
	slices.SortFunc(out, func(a, b *plugindomain.LanDestination) int { return strings.Compare(a.Label, b.Label) })
	return out, nil
}

func (m *memLanRows) Get(_ context.Context, pluginID, sourceID string) (*plugindomain.LanDestination, error) {
	d, ok := m.rows[pluginID+"/"+sourceID]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &d, nil
}

func (m *memLanRows) Upsert(_ context.Context, d *plugindomain.LanDestination) error {
	m.rows[d.PluginID+"/"+d.SourceID] = *d
	return nil
}

func (m *memLanRows) Delete(_ context.Context, pluginID, sourceID string) (bool, error) {
	_, ok := m.rows[pluginID+"/"+sourceID]
	delete(m.rows, pluginID+"/"+sourceID)
	return ok, nil
}

type fakeLanUsers struct{}

func (fakeLanUsers) GetUserByID(_ context.Context, id string) (*user.User, error) {
	if id == "adm-1" {
		return &user.User{ID: shared.UserID(id), Username: "alice-admin"}, nil
	}
	return nil, shared.ErrNotFound
}

type lanHandlerFixture struct {
	h     *adminPluginHandler
	audit *activityfakes.FakeAuditLogRepository
	rows  *memLanRows
	ips   map[string][]net.IP
	// sourceID is the source grant added.
	sourceID string
}

func newLanHandlerFixture(t *testing.T, perms ...string) *lanHandlerFixture {
	t.Helper()
	if perms == nil {
		perms = []string{plugindomain.PermissionNetworkLAN}
	}
	f := &lanHandlerFixture{
		audit: activityfakes.NewFakeAuditLogRepository(),
		rows:  &memLanRows{rows: map[string]plugindomain.LanDestination{}},
		ips:   map[string][]net.IP{"media.lan": {net.ParseIP("192.168.1.20")}},
	}
	repo := pluginfakes.NewFakePluginRepository()
	require.NoError(t, repo.Create(context.Background(), &plugindomain.Plugin{ID: "plg-lan", Name: "lan", Version: "1.0.0", Permissions: perms, Enabled: true}))
	svc := appplugin.NewLanDestinationService(repo, f.rows,
		appplugin.LanWithResolver(func(_ context.Context, host string) ([]net.IP, error) {
			if ips, ok := f.ips[host]; ok {
				return ips, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host}
		}),
		appplugin.LanWithProber(func(context.Context, appplugin.LanProbeTarget) (*x509.Certificate, error) { return nil, nil }),
		appplugin.LanWithDockerDNS(func() bool { return false }),
		appplugin.LanWithInterfaceAddrs(func() ([]net.Addr, error) { return nil, nil }),
	)
	act := appactivity.NewCommandService(activityfakes.NewFakeLoginHistoryRepository(), activityfakes.NewFakeServerMetricRepository(), f.audit, sharedfakes.NewFakeEventBus())
	f.h = &adminPluginHandler{
		enabled:         true,
		translator:      eveyi18n.NewEmpty(),
		lanDestinations: svc,
		userNames:       fakeLanUsers{},
		activitySvc:     act,
	}
	return f
}

func (f *lanHandlerFixture) grant(t *testing.T) {
	t.Helper()
	resp, err := f.h.SetPluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", InjectMode: "header", InjectName: "X-Emby-Token",
		Secret: lanTestSecret, ConfirmedIp: "192.168.1.20", ServerKind: "jellyfin",
	})
	require.NoError(t, err)
	f.sourceID = resp.GetSourceId()
	require.NotEmpty(t, f.sourceID)
}

func entriesJSON(t *testing.T, f *lanHandlerFixture, action string) []string {
	t.Helper()
	var out []string
	for _, e := range auditEntries(t, f.audit, action) {
		b, err := json.Marshal(e)
		require.NoError(t, err)
		out = append(out, string(b))
	}
	return out
}

func TestSetPluginLanDestination_GrantAuditedWithoutTheSecret(t *testing.T) {
	f := newLanHandlerFixture(t)
	f.grant(t)
	got := entriesJSON(t, f, "plugin_lan_grant")
	require.Len(t, got, 1)
	assert.NotContains(t, got[0], lanTestSecret)
	for _, want := range []string{`"host":"media.lan"`, `"port":8096`, `"ip":"192.168.1.20"`, `"inject_mode":"header"`, `"inject_name":"X-Emby-Token"`, `"adm-1"`} {
		assert.Contains(t, got[0], want)
	}

	// A change with a new key: neither key in the entry.
	_, err := f.h.SetPluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", SourceId: f.sourceID, Url: "http://media.lan:8097", InjectMode: "query", InjectName: "ApiKey",
		Secret: "another-secret-key", ConfirmedIp: "192.168.1.20",
	})
	require.NoError(t, err)
	got = entriesJSON(t, f, "plugin_lan_change")
	require.Len(t, got, 1)
	assert.NotContains(t, got[0], lanTestSecret)
	assert.NotContains(t, got[0], "another-secret-key")
	assert.Contains(t, got[0], `"previous"`)

	_, err = f.h.SetPluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: f.sourceID, Revoke: true})
	require.NoError(t, err)
	got = entriesJSON(t, f, "plugin_lan_revoke")
	require.Len(t, got, 1)
	assert.NotContains(t, got[0], "another-secret-key")
}

func TestSetPluginLanDestination_TemplateRoundTrip(t *testing.T) {
	f := newLanHandlerFixture(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	resp, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", InjectMode: "header", InjectName: "Authorization",
		InjectValueTemplate: `MediaBrowser Token="{key}"`, Secret: lanTestSecret, ConfirmedIp: "192.168.1.20",
	})
	require.NoError(t, err)
	assert.Equal(t, `MediaBrowser Token="{key}"`, resp.InjectValueTemplate)
	b, _ := json.Marshal(resp)
	assert.NotContains(t, string(b), lanTestSecret)
	got := entriesJSON(t, f, "plugin_lan_grant")
	require.Len(t, got, 1)
	assert.Contains(t, got[0], `MediaBrowser Token=\"{key}\"`)
	assert.NotContains(t, got[0], lanTestSecret)
}

func TestGetPluginLanDestination_NeverReturnsTheKey(t *testing.T) {
	f := newLanHandlerFixture(t)
	f.grant(t)
	resp, err := f.h.GetPluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: f.sourceID})
	require.NoError(t, err)
	assert.True(t, resp.Granted)
	assert.True(t, resp.HasSecret)
	assert.True(t, resp.PermissionDeclared)
	assert.Equal(t, "alice-admin", resp.GrantedByName)
	assert.Equal(t, "192.168.1.20", resp.PinnedIp)
	b, _ := json.Marshal(resp)
	assert.NotContains(t, string(b), lanTestSecret)

	f.ips["media.lan"] = []net.IP{net.ParseIP("192.168.1.77")}
	resp, err = f.h.GetPluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: f.sourceID})
	require.NoError(t, err)
	assert.True(t, resp.AddressChanged)
	assert.Equal(t, "192.168.1.77", resp.CurrentIp)
}

func TestSetPluginLanDestination_Refusals(t *testing.T) {
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	t.Run("permission missing", func(t *testing.T) {
		f := newLanHandlerFixture(t, "network")
		_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", ConfirmedIp: "192.168.1.20"})
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Contains(t, status.Convert(err).Message(), "lan_permission_missing")
		assert.Empty(t, f.rows.rows)
	})
	t.Run("ip changed", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", ConfirmedIp: "192.168.1.21"})
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Contains(t, status.Convert(err).Message(), "lan_ip_changed")
	})
	t.Run("invalid url", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", Label: "Media", Url: "http://u:p@media.lan", ConfirmedIp: "192.168.1.20"})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("secret never in an error", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
			PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", ConfirmedIp: "192.168.1.20",
			InjectMode: "header", InjectName: "Bad Name", Secret: lanTestSecret,
		})
		require.Error(t, err)
		assert.NotContains(t, err.Error(), lanTestSecret)
	})
	t.Run("invalid template", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		for _, tpl := range []string{"MediaBrowser Token", "{key}{key}", "{key}\r\nX-Evil: 1"} {
			_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
				PluginId: "plg-lan", Label: "Media", Url: "http://media.lan:8096", ConfirmedIp: "192.168.1.20",
				InjectMode: "header", InjectName: "Authorization", InjectValueTemplate: tpl, Secret: lanTestSecret,
			})
			assert.Equal(t, codes.InvalidArgument, status.Code(err), tpl)
			assert.Contains(t, status.Convert(err).Message(), "lan_invalid_template")
			assert.NotContains(t, err.Error(), lanTestSecret)
		}
		assert.Empty(t, f.rows.rows)
	})
	t.Run("plugin system disabled", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		f.h.enabled = false
		_, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", Revoke: true})
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})
	t.Run("not wired", func(t *testing.T) {
		h := &adminPluginHandler{enabled: true, translator: eveyi18n.NewEmpty()}
		_, err := h.GetPluginLanDestination(ctx, &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-lan"})
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})
	t.Run("unknown plugin", func(t *testing.T) {
		f := newLanHandlerFixture(t)
		_, err := f.h.GetPluginLanDestination(ctx, &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-nope"})
		assert.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestProbePluginLanDestination_PlainHTTP(t *testing.T) {
	f := newLanHandlerFixture(t)
	resp, err := f.h.ProbePluginLanDestination(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.ProbePluginLanDestinationRequest{PluginId: "plg-lan", Url: "http://media.lan:8096"})
	require.NoError(t, err)
	assert.True(t, resp.PlainHttp)
	assert.True(t, resp.Reachable)
	assert.Equal(t, "192.168.1.20", resp.ResolvedIp)
	assert.Empty(t, f.rows.rows, "a probe stores nothing")
}

func TestChangedConfigKeys_NamesNoValue(t *testing.T) {
	got := changedConfigKeys(map[string]any{"a": "1", "b": "x", "gone": "y"}, map[string]any{"a": "1", "b": "z", "new": "w"})
	assert.Equal(t, []string{"b", "gone", "new"}, got)
}

func TestAuditSource_DropsCredentialsAndQuery(t *testing.T) {
	assert.Equal(t, "https://github.com/o/r/releases/x.zip", auditSource("https://tok:x@github.com/o/r/releases/x.zip?token=abc#f"))
	assert.Equal(t, "/data/x.zip", auditSource("/data/x.zip?x"))
	assert.Empty(t, auditSource(" "))
}

func TestLanAutoRevokeAuditor_EmptyUserAndReason(t *testing.T) {
	audit := activityfakes.NewFakeAuditLogRepository()
	act := appactivity.NewCommandService(activityfakes.NewFakeLoginHistoryRepository(), activityfakes.NewFakeServerMetricRepository(), audit, sharedfakes.NewFakeEventBus())
	hook := NewLanAutoRevokeAuditor(act)
	hook(context.Background(), &plugindomain.LanDestination{PluginID: "plg-lan", Host: "media.lan", Secret: lanTestSecret}, "permissions changed by the update from 1.0.0 to 1.1.0")
	got := auditEntries(t, audit, "plugin_lan_revoke")
	require.Len(t, got, 1)
	assert.Empty(t, got[0].UserID)
	b, _ := json.Marshal(got[0])
	assert.NotContains(t, string(b), lanTestSecret)
	assert.Contains(t, string(b), "1.0.0 to 1.1.0")
}

func TestPluginLanDestinations_SeveralSourcesListedGotAndRevoked(t *testing.T) {
	f := newLanHandlerFixture(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	f.ips["plex.lan"] = []net.IP{net.ParseIP("192.168.1.21")}
	living, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Label: "Living room", ServerKind: "Jellyfin", Url: "http://media.lan:8096", ConfirmedIp: "192.168.1.20",
		InjectMode: "header", InjectName: "Authorization", InjectValueTemplate: `MediaBrowser Token="{key}"`, Secret: lanTestSecret,
	})
	require.NoError(t, err)
	home, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Label: "Home", ServerKind: "plex", Url: "http://plex.lan:32400", ConfirmedIp: "192.168.1.21",
		InjectMode: "header", InjectName: "X-Plex-Token", Secret: "another-secret-key",
	})
	require.NoError(t, err)
	assert.Equal(t, "jellyfin", living.ServerKind)
	assert.Equal(t, "Living room", living.Label)
	assert.NotEqual(t, living.SourceId, home.SourceId)

	list, err := f.h.ListPluginLanDestinations(ctx, &eveyv1.ListPluginLanDestinationsRequest{PluginId: "plg-lan"})
	require.NoError(t, err)
	assert.True(t, list.PermissionDeclared)
	require.Len(t, list.Destinations, 2)
	assert.Equal(t, "Home", list.Destinations[0].Label)
	assert.Equal(t, "plex", list.Destinations[0].ServerKind)
	assert.Equal(t, "Living room", list.Destinations[1].Label)
	b, _ := json.Marshal(list)
	assert.NotContains(t, string(b), lanTestSecret)
	assert.NotContains(t, string(b), "another-secret-key")

	got, err := f.h.GetPluginLanDestination(ctx, &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: home.SourceId})
	require.NoError(t, err)
	assert.Equal(t, "plex.lan", got.Host)
	_, err = f.h.GetPluginLanDestination(ctx, &eveyv1.GetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: "src-gone"})
	assert.Equal(t, codes.NotFound, status.Code(err))

	_, err = f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Label: " home ", Url: "http://plex.lan:32400", ConfirmedIp: "192.168.1.21",
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "lan_label_taken")
	_, err = f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{
		PluginId: "plg-lan", Url: "http://plex.lan:32400", ConfirmedIp: "192.168.1.21",
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "lan_invalid_label")

	revoked, err := f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", SourceId: living.SourceId, Revoke: true})
	require.NoError(t, err)
	assert.False(t, revoked.Granted)
	assert.Equal(t, living.SourceId, revoked.SourceId)
	assert.True(t, revoked.PermissionDeclared)
	entries := entriesJSON(t, f, "plugin_lan_revoke")
	require.Len(t, entries, 1)
	assert.Contains(t, entries[0], living.SourceId)
	assert.Contains(t, entries[0], `"label":"Living room"`)
	list, err = f.h.ListPluginLanDestinations(ctx, &eveyv1.ListPluginLanDestinationsRequest{PluginId: "plg-lan"})
	require.NoError(t, err)
	require.Len(t, list.Destinations, 1)
	assert.Equal(t, home.SourceId, list.Destinations[0].SourceId)

	_, err = f.h.SetPluginLanDestination(ctx, &eveyv1.SetPluginLanDestinationRequest{PluginId: "plg-lan", Revoke: true})
	assert.Equal(t, codes.InvalidArgument, status.Code(err), "a revoke names its source")
}
