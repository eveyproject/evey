package historyimport

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// fakeSources is the plugin's granted sources, by id.
type fakeSources map[string]*plugin.LanDestination

func (f fakeSources) Get(_ context.Context, pluginID, sourceID string) (*plugin.LanDestination, error) {
	if d, ok := f[sourceID]; ok && d.PluginID == pluginID {
		cp := *d
		return &cp, nil
	}
	return nil, shared.ErrNotFound
}

const (
	srcLiving = "src-living"
	srcHome   = "src-home"
)

// withSources gives the harness two sources of testPlugin, a Jellyfin and a
// Plex.
func withSources(h *harness) {
	h.svc.sources = fakeSources{
		srcLiving: {PluginID: testPlugin, SourceID: srcLiving, Label: "Living room", ServerKind: "jellyfin"},
		srcHome:   {PluginID: testPlugin, SourceID: srcHome, Label: "Home", ServerKind: "plex"},
	}
}

// sourceAsker answers each export with the records of that source, sent
// under the source id the payload carries, and keeps every payload.
type sourceAsker struct {
	mu       sync.Mutex
	payloads []map[string]any
}

func (a *sourceAsker) wire(h *harness, records map[string][]Record) {
	h.asker.users = []plugin.HistoryUser{}
	h.asker.fn = func(ctx context.Context, pluginID, event string, payload map[string]any) (map[string]any, bool, error) {
		a.mu.Lock()
		a.payloads = append(a.payloads, payload)
		a.mu.Unlock()
		sid, _ := payload["source_id"].(string)
		var mine []Record
		for _, r := range records[sid] {
			if r.SourceUserID == payload["source_user_id"] {
				mine = append(mine, r)
			}
		}
		if _, err := h.svc.Ingest(ctx, pluginID, sid, mine); err != nil {
			return nil, false, err
		}
		return map[string]any{"sent": float64(len(mine))}, true, nil
	}
}

func waitSource(t *testing.T, s *Service, sourceID string) Status {
	t.Helper()
	var st Status
	require.Eventually(t, func() bool {
		var err error
		st, err = s.Status(context.Background(), testPlugin, sourceID)
		require.NoError(t, err)
		return st.Phase != PhasePreviewing
	}, 5*time.Second, 5*time.Millisecond, "the preview run ends")
	return st
}

func TestSources_MappingsPreviewsAndReportsAreIndependent(t *testing.T) {
	h := newHarness(t)
	withSources(h)
	ctx := context.Background()
	h.movieAt("10", "m1")
	h.movieAt("20", "m2")
	a := &sourceAsker{}
	a.wire(h, map[string][]Record{srcLiving: {movie("10")}, srcHome: {movieFor(bob, "20", true, 0, 1, testNow)}})

	_, err := h.svc.SetMapping(ctx, testPlugin, srcLiving, []MappingEntry{alice})
	require.NoError(t, err)
	_, err = h.svc.SetMapping(ctx, testPlugin, srcHome, []MappingEntry{bob})
	require.NoError(t, err)
	living, err := h.svc.Mapping(ctx, testPlugin, srcLiving)
	require.NoError(t, err)
	home, err := h.svc.Mapping(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.Equal(t, []MappingEntry{alice}, living)
	assert.Equal(t, []MappingEntry{bob}, home)

	_, err = h.svc.StartPreview(ctx, testPlugin, srcLiving, "admin")
	require.NoError(t, err)
	require.Equal(t, PhasePreviewReady, waitSource(t, h.svc, srcLiving).Phase)
	_, err = h.svc.StartPreview(ctx, testPlugin, srcHome, "admin")
	require.NoError(t, err)
	require.Equal(t, PhasePreviewReady, waitSource(t, h.svc, srcHome).Phase)

	pvLiving, err := h.svc.GetPreview(ctx, testPlugin, srcLiving)
	require.NoError(t, err)
	pvHome, err := h.svc.GetPreview(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	require.NotNil(t, pvLiving, "the second source's preview leaves the first one in place")
	require.NotNil(t, pvHome)
	assert.Equal(t, srcLiving, pvLiving.SourceID)
	assert.Equal(t, srcHome, pvHome.SourceID)
	require.Len(t, pvLiving.Users, 1)
	require.Len(t, pvHome.Users, 1)
	assert.Equal(t, alice.SourceUserID, pvLiving.Users[0].Entry.SourceUserID)
	assert.Equal(t, bob.SourceUserID, pvHome.Users[0].Entry.SourceUserID)

	// The preview of one source is applied with its own id only.
	_, err = h.svc.Apply(ctx, testPlugin, srcHome, pvLiving.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewMissing)
	_, err = h.svc.Apply(ctx, testPlugin, srcLiving, pvLiving.ID, nil, nil, "admin")
	require.NoError(t, err)
	assert.True(t, h.states.get("p1", "m1").Completed)
	assert.False(t, h.states.get("p2", "m2").Exists, "the other source's preview is not written")

	rep, _ := h.store.GetReport(ctx, testPlugin, srcLiving)
	require.NotNil(t, rep)
	rep, _ = h.store.GetReport(ctx, testPlugin, srcHome)
	assert.Nil(t, rep)
	st, err := h.svc.Status(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.Equal(t, PhasePreviewReady, st.Phase)
	st, err = h.svc.Status(ctx, testPlugin, srcLiving)
	require.NoError(t, err)
	assert.Equal(t, PhaseApplied, st.Phase)
}

func TestSources_EventPayloadsCarrySourceAndServerKind(t *testing.T) {
	h := newHarness(t)
	withSources(h)
	ctx := context.Background()
	var usersPayload map[string]any
	h.asker.typed = func(_ context.Context, _, event string, payload map[string]any) (plugin.Answer, error) {
		if event == UsersEvent {
			usersPayload = payload
		}
		return plugin.Answer{Handled: true, HistoryUsers: &plugin.HistoryUsersAnswer{}}, nil
	}
	_, err := h.svc.ListSourceUsers(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"source_id": srcHome, "server_kind": "plex"}, usersPayload)

	h.asker.typed = nil
	a := &sourceAsker{}
	a.wire(h, map[string][]Record{})
	_, err = h.svc.SetMapping(ctx, testPlugin, srcLiving, []MappingEntry{alice})
	require.NoError(t, err)
	_, err = h.svc.StartPreview(ctx, testPlugin, srcLiving, "admin")
	require.NoError(t, err)
	waitSource(t, h.svc, srcLiving)
	a.mu.Lock()
	defer a.mu.Unlock()
	require.Len(t, a.payloads, 1)
	assert.Equal(t, srcLiving, a.payloads[0]["source_id"])
	assert.Equal(t, "jellyfin", a.payloads[0]["server_kind"])
	assert.Equal(t, alice.SourceUserID, a.payloads[0]["source_user_id"], "the existing fields stay")
	assert.Equal(t, alice.SourceUserName, a.payloads[0]["source_user_name"])
}

func TestSources_UnknownOrMissingSourceIsRefused(t *testing.T) {
	h := newHarness(t)
	withSources(h)
	ctx := context.Background()
	_, err := h.svc.Mapping(ctx, testPlugin, "")
	require.ErrorIs(t, err, ErrSourceRequired)
	_, err = h.svc.SetMapping(ctx, testPlugin, "src-gone", []MappingEntry{alice})
	require.ErrorIs(t, err, ErrSourceNotFound)
	_, err = h.svc.StartPreview(ctx, testPlugin, "src-gone", "admin")
	require.ErrorIs(t, err, ErrSourceNotFound)
	_, err = h.svc.Status(ctx, testPlugin, "src-gone")
	require.ErrorIs(t, err, ErrSourceNotFound)
	_, err = h.svc.ListSourceUsers(ctx, testPlugin, "src-gone")
	require.ErrorIs(t, err, ErrSourceNotFound)
}

func TestSources_OneRunPerPluginAndRecordsOfAnotherSourceRefused(t *testing.T) {
	h := newHarness(t)
	withSources(h)
	ctx := context.Background()
	h.movieAt("10", "m1")
	_, err := h.svc.SetMapping(ctx, testPlugin, srcLiving, []MappingEntry{alice})
	require.NoError(t, err)
	_, err = h.svc.SetMapping(ctx, testPlugin, srcHome, []MappingEntry{alice})
	require.NoError(t, err)
	release := make(chan struct{})
	var wrong error
	h.asker.users = []plugin.HistoryUser{}
	h.asker.fn = func(ctx context.Context, pluginID, _ string, _ map[string]any) (map[string]any, bool, error) {
		<-release
		_, wrong = h.svc.Ingest(ctx, pluginID, srcHome, []Record{movie("10")})
		_, ingErr := h.svc.Ingest(ctx, pluginID, srcLiving, []Record{movie("10")})
		return map[string]any{"sent": float64(1)}, true, ingErr
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, srcLiving, "admin")
	require.NoError(t, err)
	_, err = h.svc.StartPreview(ctx, testPlugin, srcHome, "admin")
	require.ErrorIs(t, err, ErrImportRunning, "one preview runs per plugin at a time")
	st, err := h.svc.Status(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.True(t, st.NeverRun, "the other source shows its own state, not the running one")
	close(release)
	st = waitSource(t, h.svc, srcLiving)
	require.ErrorIs(t, wrong, ErrSourceMismatch)
	assert.Equal(t, 1, st.Counts.Imported, "only the running source's records count")
}

func TestSources_ForgetSourceDropsItsPreviewAndStopsItsRun(t *testing.T) {
	h := newHarness(t)
	withSources(h)
	ctx := context.Background()
	h.movieAt("10", "m1")
	a := &sourceAsker{}
	a.wire(h, map[string][]Record{srcLiving: {movie("10")}, srcHome: {movie("10")}})
	for _, sid := range []string{srcLiving, srcHome} {
		_, err := h.svc.SetMapping(ctx, testPlugin, sid, []MappingEntry{alice})
		require.NoError(t, err)
		_, err = h.svc.StartPreview(ctx, testPlugin, sid, "admin")
		require.NoError(t, err)
		require.Equal(t, PhasePreviewReady, waitSource(t, h.svc, sid).Phase)
	}
	h.svc.ForgetSource(testPlugin, srcLiving)
	pv, err := h.svc.GetPreview(ctx, testPlugin, srcLiving)
	require.NoError(t, err)
	assert.Nil(t, pv, "the revoked source's preview is gone")
	pv, err = h.svc.GetPreview(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.NotNil(t, pv, "the other source keeps its preview")

	// A run of a source revoked meanwhile refuses its records and keeps no
	// preview.
	release := make(chan struct{})
	var late error
	h.asker.fn = func(ctx context.Context, pluginID, _ string, _ map[string]any) (map[string]any, bool, error) {
		<-release
		_, late = h.svc.Ingest(ctx, pluginID, srcHome, []Record{movie("10")})
		return map[string]any{"sent": float64(0)}, true, nil
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, srcHome, "admin")
	require.NoError(t, err)
	h.svc.ForgetSource(testPlugin, srcHome)
	assert.False(t, h.svc.Active(testPlugin))
	close(release)
	require.Eventually(t, func() bool {
		h.svc.mu.Lock()
		defer h.svc.mu.Unlock()
		return h.svc.runs[testPlugin] == nil
	}, 5*time.Second, 5*time.Millisecond)
	require.ErrorIs(t, late, ErrNoImportRunning)
	pv, err = h.svc.GetPreview(ctx, testPlugin, srcHome)
	require.NoError(t, err)
	assert.Nil(t, pv)
}
