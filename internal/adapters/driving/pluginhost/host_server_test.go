package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/library"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

type fakeMediaQuerier struct {
	items   map[string]*library.MediaItem
	listErr error
	cntErr  error
}

func (f *fakeMediaQuerier) GetByID(_ context.Context, id shared.MediaItemID) (*library.MediaItem, error) {
	item, ok := f.items[string(id)]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return item, nil
}

func (f *fakeMediaQuerier) List(_ context.Context, filter library.ListMediaItemsFilter) ([]*library.MediaItem, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var result []*library.MediaItem
	for _, item := range f.items {
		if filter.LibraryID != nil && item.LibraryID != *filter.LibraryID {
			continue
		}
		result = append(result, item)
	}
	return result, nil
}

func (f *fakeMediaQuerier) Count(_ context.Context, filter library.ListMediaItemsFilter) (int, error) {
	if f.cntErr != nil {
		return 0, f.cntErr
	}
	items, err := f.List(context.Background(), filter)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

type fakeConfigStore struct {
	plugins     map[string]*plugindomain.Plugin
	updateErr   error
	updateCalls int
	// afterGet runs once the caller has its snapshot, before it writes back.
	// That interval is the whole point of the read-modify-write hazard: an
	// admin's revocation landing there is invisible to the reader.
	afterGet func()
}

func (f *fakeConfigStore) GetByID(_ context.Context, id string) (*plugindomain.Plugin, error) {
	p, ok := f.plugins[id]
	if !ok {
		return nil, shared.ErrNotFound
	}
	snapshot := clonePlugin(p)
	if f.afterGet != nil {
		hook := f.afterGet
		f.afterGet = nil // once: the admin revokes a single time
		hook()
	}
	return snapshot, nil
}

// UpdateConfig writes ONLY the config field, like the SQL it stands in for. If
// this fake stored the whole record instead, a test would pass while the real
// UPDATE replayed permissions and enabled from the caller's stale snapshot -
// which is the bug the narrow write exists to prevent.
// SetConfigValue merges one key into the record held NOW, like the single
// jsonb_set statement it stands in for.
func (f *fakeConfigStore) SetConfigValue(_ context.Context, id, key string, value any, maxKeys int) error {
	f.updateCalls++
	if f.updateErr != nil {
		return f.updateErr
	}
	p, ok := f.plugins[id]
	if !ok {
		return shared.ErrNotFound
	}
	if _, exists := p.Config[key]; !exists && len(p.Config) >= maxKeys {
		return plugindomain.ErrConfigFull
	}
	cp := clonePlugin(p)
	cp.Config = make(map[string]any, len(p.Config)+1)
	maps.Copy(cp.Config, p.Config)
	cp.Config[key] = value
	f.plugins[id] = cp
	return nil
}

func (f *fakeConfigStore) UpdateConfig(_ context.Context, id string, config map[string]any) error {
	f.updateCalls++
	if f.updateErr != nil {
		return f.updateErr
	}
	p, ok := f.plugins[id]
	if !ok {
		return shared.ErrNotFound
	}
	cp := clonePlugin(p)
	cp.Config = make(map[string]any, len(config))
	maps.Copy(cp.Config, config)
	f.plugins[id] = cp
	return nil
}

// clonePlugin detaches the stored record from the caller's pointer (see
// cloneProfile in internal/domain/user/fakes/profile_repo.go for the same
// rationale): SetConfig mutates the plugin it gets back from GetByID
// in-place before persisting, so without this clone a test can't tell an
// in-memory mutation from an actually-saved one - dropping the Update call
// in production would still leave GetConfig reading the mutated pointer.
func clonePlugin(p *plugindomain.Plugin) *plugindomain.Plugin {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Config != nil {
		cp.Config = maps.Clone(p.Config)
	}
	return &cp
}

type fakeEventBus struct {
	published  []shared.Event
	publishErr error
}

func (b *fakeEventBus) Publish(_ context.Context, event shared.Event) error {
	if b.publishErr != nil {
		return b.publishErr
	}
	b.published = append(b.published, event)
	return nil
}

func (b *fakeEventBus) Subscribe(_ string, _ func(ctx context.Context, event shared.Event)) string {
	return ""
}

func (b *fakeEventBus) Unsubscribe(_ string) {}

type fakePluginLogger struct {
	entries []string
}

func (l *fakePluginLogger) WriteLog(_, line string) {
	l.entries = append(l.entries, line)
}

func newTestHostServer() *HostServer {
	year := 2024
	media := &fakeMediaQuerier{items: map[string]*library.MediaItem{
		"m1": {
			ID: "m1", LibraryID: "lib1", Title: "Test Movie", Type: "movie",
			Catalog: &library.MediaCatalog{
				Year:        &year,
				ProviderIDs: map[string]string{"tmdb": "123"},
				Genres:      []string{"Action"},
			},
			ParentID: "p1", Overview: "desc",
			File: &library.MediaFile{Path: "/movies/test.mkv"},
		},
	}}
	plugins := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{
		"plg-1": {ID: "plg-1", Config: map[string]any{"key1": "val1"}},
		"plg-2": {ID: "plg-2", Config: nil},
	}}
	bus := &fakeEventBus{}
	logger := &fakePluginLogger{}
	return NewHostServer(media, plugins, bus, logger, nil)
}

func ctxWithPluginID(pluginID string) context.Context {
	return context.WithValue(context.Background(), pluginIDKey{}, pluginID)
}

// --- PluginIDFromCtx ---

func TestPluginIDFromCtx_Empty(t *testing.T) {
	assert.Empty(t, PluginIDFromCtx(context.Background()))
}

func TestPluginIDFromCtx_Set(t *testing.T) {
	ctx := ctxWithPluginID("plg-x")
	assert.Equal(t, "plg-x", PluginIDFromCtx(ctx))
}

// --- GetMediaItem ---

func TestHostGetMediaItem(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.GetMediaItem(ctx, &pluginv1.GetMediaItemRequest{Id: "m1"})
	require.NoError(t, err)
	assert.Equal(t, "m1", resp.Id)
	assert.Equal(t, "Test Movie", resp.Title)
	assert.Equal(t, int32(2024), resp.Year)
	assert.Equal(t, map[string]string{"tmdb": "123"}, resp.ProviderIds)
	assert.Equal(t, "p1", resp.ParentId)
	assert.Equal(t, "desc", resp.Overview)
	assert.Equal(t, "/movies/test.mkv", resp.FilePath)
	assert.Equal(t, []string{"Action"}, resp.Genres)
}

func TestHostGetMediaItemNotFound(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	_, err := h.GetMediaItem(ctx, &pluginv1.GetMediaItemRequest{Id: "nonexistent"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.NotFound, st.Code())
}

func TestHostGetMediaItem_EmptyID(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	_, err := h.GetMediaItem(ctx, &pluginv1.GetMediaItemRequest{Id: ""})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.InvalidArgument, st.Code())
}

// --- ListMediaItems ---

func TestHostListMediaItems(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.ListMediaItems(ctx, &pluginv1.ListMediaItemsRequest{LibraryId: "lib1"})
	require.NoError(t, err)
	assert.Len(t, resp.Items, 1)
	assert.Equal(t, int32(1), resp.Total)
}

func TestHostListMediaItems_WithFilters(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.ListMediaItems(ctx, &pluginv1.ListMediaItemsRequest{
		Type:     "movie",
		ParentId: "p1",
		Limit:    10,
		Offset:   0,
	})
	require.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestHostListMediaItems_NoMatch(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.ListMediaItems(ctx, &pluginv1.ListMediaItemsRequest{LibraryId: "nonexistent"})
	require.NoError(t, err)
	assert.Empty(t, resp.Items)
	assert.Equal(t, int32(0), resp.Total)
}

func TestHostListMediaItems_ListError(t *testing.T) {
	media := &fakeMediaQuerier{
		items:   map[string]*library.MediaItem{},
		listErr: errors.New("db error"),
	}
	h := NewHostServer(media, &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{}}, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	_, err := h.ListMediaItems(ctx, &pluginv1.ListMediaItemsRequest{})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Internal, st.Code())
}

func TestHostListMediaItems_CountError(t *testing.T) {
	media := &fakeMediaQuerier{
		items:  map[string]*library.MediaItem{},
		cntErr: errors.New("count error"),
	}
	h := NewHostServer(media, &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{}}, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	_, err := h.ListMediaItems(ctx, &pluginv1.ListMediaItemsRequest{})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Internal, st.Code())
}

// --- GetUserPreferences ---

func TestHostGetUserPreferencesUnimplemented(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	_, err := h.GetUserPreferences(ctx, &pluginv1.GetUserPreferencesRequest{})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Unimplemented, st.Code())
}

// --- UpdateMetadata ---

// recordedTexts keeps what UpdateMetadata stores. base stands for what the
// plugin already stores on other items.
type recordedTexts struct {
	texts []library.PluginText
	base  library.PluginTextUsage
}

// Usage counts the latest text per item and locale, as the table keeps them.
func (r *recordedTexts) Usage(_ context.Context, pluginID, item, locale string) (library.PluginTextUsage, error) {
	u := r.base
	latest := map[[2]string]library.PluginText{}
	for _, t := range r.texts {
		if t.PluginID == pluginID {
			latest[[2]string{t.MediaItemID, t.Locale}] = t
		}
	}
	for k, t := range latest {
		if t.Empty() || (k[0] == item && (locale == "" || k[1] == locale)) {
			continue
		}
		u.Rows++
		u.Bytes += t.Size()
		if k[0] == item {
			u.ItemLocales++
		}
	}
	return u, nil
}

func (r *recordedTexts) ReplaceForItem(context.Context, string, string, []library.PluginText) error {
	return nil
}

func (r *recordedTexts) ReplaceLocale(_ context.Context, t library.PluginText) error {
	r.texts = append(r.texts, t)
	return nil
}

func (r *recordedTexts) DisplayedForLocale(context.Context, []string, string) (map[string][]library.PluginText, error) {
	return nil, nil
}

func newMetadataHostServer() (*HostServer, *recordedTexts) {
	h := newTestHostServer()
	store := h.plugins.(*fakeConfigStore)
	store.plugins["plg-meta"] = &plugindomain.Plugin{ID: "plg-meta", Capabilities: []string{plugindomain.CapabilityMetadataProvider}}
	h.mediaItems.(*fakeMediaQuerier).items["e1"] = &library.MediaItem{ID: "e1", Type: library.Episode}
	texts := &recordedTexts{}
	return h.WithPluginTexts(texts), texts
}

func TestHostUpdateMetadataUnavailableWithoutStore(t *testing.T) {
	h := newTestHostServer()
	_, err := h.UpdateMetadata(ctxWithPluginID("plg-1"), &pluginv1.UpdateMetadataRequest{})
	assert.Equal(t, codes.Unimplemented, status.Code(err))
}

// A metadata plugin's text for one locale is stored under its id, the locale
// shortened to its language.
func TestHostUpdateMetadataStoresTheText(t *testing.T) {
	h, texts := newMetadataHostServer()
	resp, err := h.UpdateMetadata(ctxWithPluginID("plg-meta"), &pluginv1.UpdateMetadataRequest{
		MediaItemId: "m1",
		Fields:      map[string]string{"locale": "fr-FR", "overview": " Un résumé. ", "tagline": "Accroche"},
	})
	require.NoError(t, err)
	assert.True(t, resp.Success)
	assert.Equal(t, []library.PluginText{{MediaItemID: "m1", PluginID: "plg-meta", Locale: "fr", Overview: "Un résumé.", Tagline: "Accroche"}}, texts.texts)
}

func TestHostUpdateMetadataRefusals(t *testing.T) {
	h, texts := newMetadataHostServer()
	big := string(make([]byte, 9000))
	for name, tc := range map[string]struct {
		plugin string
		req    *pluginv1.UpdateMetadataRequest
		code   codes.Code
	}{
		"not a metadata plugin": {"plg-1", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"locale": "fr", "overview": "x"}}, codes.PermissionDenied},
		"provider ids":          {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"locale": "fr"}, ProviderIds: map[string]string{"tmdb": "1"}}, codes.InvalidArgument},
		"unknown field":         {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"locale": "fr", "poster": "x"}}, codes.InvalidArgument},
		"no locale":             {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"overview": "x"}}, codes.InvalidArgument},
		"bad locale":            {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"locale": "1x", "overview": "x"}}, codes.InvalidArgument},
		"oversized":             {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "m1", Fields: map[string]string{"locale": "fr", "overview": big}}, codes.InvalidArgument},
		"unknown item":          {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "nope", Fields: map[string]string{"locale": "fr", "overview": "x"}}, codes.NotFound},
		"episode":               {"plg-meta", &pluginv1.UpdateMetadataRequest{MediaItemId: "e1", Fields: map[string]string{"locale": "fr", "overview": "x"}}, codes.FailedPrecondition},
	} {
		_, err := h.UpdateMetadata(ctxWithPluginID(tc.plugin), tc.req)
		assert.Equal(t, tc.code, status.Code(err), name)
	}
	assert.Empty(t, texts.texts)
}

// --- EmitEvent ---

func TestHostEmitEvent(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")
	bus := h.events.(*fakeEventBus)

	_, err := h.EmitEvent(ctx, &pluginv1.EmitEventRequest{EventType: "custom.event"})
	require.NoError(t, err)
	require.Len(t, bus.published, 1)
	assert.Equal(t, "plugin.event.custom.event", bus.published[0].EventName())
}

func TestHostEmitEvent_WithPayload(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")
	bus := h.events.(*fakeEventBus)

	payload, err := structpb.NewStruct(map[string]any{"key": "value"})
	require.NoError(t, err)

	_, err = h.EmitEvent(ctx, &pluginv1.EmitEventRequest{
		EventType: "test.payload",
		Payload:   payload, //nolint:staticcheck // the deprecated payload still works
	})
	require.NoError(t, err)
	require.Len(t, bus.published, 1)
}

func TestHostEmitEvent_PublishError(t *testing.T) {
	bus := &fakeEventBus{publishErr: errors.New("bus down")}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{}}, bus, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	_, err := h.EmitEvent(ctx, &pluginv1.EmitEventRequest{EventType: "fail"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Internal, st.Code())
}

// --- Log ---

func TestHostLog(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")
	logger := h.logger.(*fakePluginLogger)

	_, err := h.Log(ctx, &pluginv1.LogRequest{
		Level:   pluginv1.LogLevel_LOG_LEVEL_INFO,
		Message: "test log message",
	})
	require.NoError(t, err)
	require.Len(t, logger.entries, 1)
	assert.Contains(t, logger.entries[0], "test log message")
}

func TestHostLog_WithFields(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")
	logger := h.logger.(*fakePluginLogger)

	_, err := h.Log(ctx, &pluginv1.LogRequest{
		Level:   pluginv1.LogLevel_LOG_LEVEL_ERROR,
		Message: "err happened",
		Fields:  map[string]string{"code": "500", "detail": "timeout"},
	})
	require.NoError(t, err)
	require.Len(t, logger.entries, 1)
	assert.Contains(t, logger.entries[0], "[ERROR]")
	assert.Contains(t, logger.entries[0], "err happened")
	assert.Contains(t, logger.entries[0], "code=500")
}

func TestHostLog_UnspecifiedLevel(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")
	logger := h.logger.(*fakePluginLogger)

	_, err := h.Log(ctx, &pluginv1.LogRequest{
		Level:   pluginv1.LogLevel_LOG_LEVEL_UNSPECIFIED,
		Message: "default level",
	})
	require.NoError(t, err)
	require.Len(t, logger.entries, 1)
	assert.Contains(t, logger.entries[0], "[INFO]")
}

func TestHostLog_NilLogger(t *testing.T) {
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{}}, &fakeEventBus{}, nil, nil)
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.Log(ctx, &pluginv1.LogRequest{
		Level:   pluginv1.LogLevel_LOG_LEVEL_INFO,
		Message: "no logger",
	})
	require.NoError(t, err)
	assert.NotNil(t, resp)
}

// --- GetConfig ---

func TestHostGetConfig(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "key1"})
	require.NoError(t, err)
	assert.True(t, resp.Found)
	assert.Equal(t, "val1", resp.Value)
}

func TestHostGetConfigNotFound(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "nonexistent"})
	require.NoError(t, err)
	assert.False(t, resp.Found)
}

func TestHostGetConfig_PluginNotFound(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("unknown-plugin")

	_, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "key1"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.NotFound, st.Code())
}

// --- SetConfig ---

func TestHostSetConfig(t *testing.T) {
	store := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{
		"plg-1": {ID: "plg-1", Config: map[string]any{"key1": "val1"}},
	}}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "newkey", Value: "newval"})
	require.NoError(t, err)

	// The store, not just the response, must have been asked to persist:
	// GetByID/Update in the fake return/store deep copies, so a handler that
	// mutates its in-memory plugin without calling Update can't fake this.
	assert.Equal(t, 1, store.updateCalls, "SetConfig must persist through Update")
	assert.Equal(t, "newval", store.plugins["plg-1"].Config["newkey"], "the stored plugin must reflect the new key")

	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "newkey"})
	require.NoError(t, err)
	assert.True(t, resp.Found)
	assert.Equal(t, "newval", resp.Value)
}

// SetConfig is the ONE HostService RPC a plugin may call with no permission at
// all (methodPermissions maps it to nil). It used to persist through the blind
// full-row Update, so the row it wrote back was whatever its own GetByID had
// read - permissions, external_fetch, enabled, status and all. A plugin calling
// it in a loop only had to land one write across an admin's revocation to
// restore the permission, re-enable itself, or wipe the error state the runtime
// had recorded about its crash. external_fetch bit hardest: the broker re-reads
// it from the DB on every call, so there is no cache to invalidate.
func TestHostSetConfig_CannotReplayTheRowItRead(t *testing.T) {
	stored := &plugindomain.Plugin{
		ID:            "plg-1",
		Config:        map[string]any{"key1": "val1"},
		Permissions:   []string{"network"},
		ExternalFetch: []string{"https://api.example.com"},
		Enabled:       true,
		Status:        "running",
	}
	store := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{"plg-1": stored}}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	// The race is INSIDE the handler: it reads the row, and the admin's
	// revocation lands before it writes back. A plugin calling SetConfig in a
	// loop hits that window - it is one Postgres round-trip wide - so the hook
	// makes the timing deterministic instead of hopeful.
	store.afterGet = func() {
		store.plugins["plg-1"] = &plugindomain.Plugin{
			ID:            "plg-1",
			Config:        map[string]any{"key1": "val1"},
			Permissions:   nil,
			ExternalFetch: nil,
			Enabled:       false,
			Status:        "error",
			ErrorMessage:  "crashed",
		}
	}

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "newkey", Value: "newval"})
	require.NoError(t, err)

	got := store.plugins["plg-1"]
	assert.Equal(t, "newval", got.Config["newkey"], "the config write itself must land")
	assert.Empty(t, got.Permissions, "a revoked permission must not come back through a config write")
	assert.Empty(t, got.ExternalFetch, "a revoked fetch allow-list must not come back")
	assert.False(t, got.Enabled, "a disabled plugin must not re-enable itself")
	assert.Equal(t, plugindomain.PluginStatus("error"), got.Status, "a plugin must not erase its own crash status")
	assert.Equal(t, "crashed", got.ErrorMessage)
}

// The other half of the same window: an admin saving the plugin's form between
// the plugin's read and its write. Writing back the whole config snapshot the
// plugin read erased what the admin had just saved (a secret retyped, a key
// removed came back). Only the plugin's own key may change.
func TestHostSetConfig_KeepsTheAdminsConcurrentSave(t *testing.T) {
	store := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{
		"plg-1": {ID: "plg-1", Config: map[string]any{"key1": "val1", "old": "x"}},
	}}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil)
	store.afterGet = func() {
		cp := clonePlugin(store.plugins["plg-1"])
		cp.Config = map[string]any{"key1": "admin", "token": "t"}
		store.plugins["plg-1"] = cp
	}

	_, err := h.SetConfig(ctxWithPluginID("plg-1"), &pluginv1.SetConfigRequest{Key: "newkey", Value: "newval"})
	require.NoError(t, err)

	assert.Equal(t, map[string]any{"key1": "admin", "token": "t", "newkey": "newval"}, store.plugins["plg-1"].Config,
		"the admin's save survives and only the plugin's key is added")
}

// Nothing else bounds this store: MaxRecvMsgSize caps one call, not the config
// JSON growing across thousands of them, and the RPC needs no permission.
func TestHostSetConfig_BoundsKeysAndValues(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-2")

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "", Value: "v"})
	require.Error(t, err, "an empty key is not a key")

	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: strings.Repeat("k", maxConfigKeyLen+1), Value: "v"})
	require.Error(t, err)
	st, _ := status.FromError(err)
	assert.Equal(t, codes.InvalidArgument, st.Code())

	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "k", Value: strings.Repeat("v", maxConfigValueLen+1)})
	require.Error(t, err)

	for i := range maxConfigKeys {
		_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: fmt.Sprintf("k%d", i), Value: "v"})
		require.NoError(t, err)
	}
	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "one-too-many", Value: "v"})
	require.Error(t, err, "the key count must be bounded")
	st, _ = status.FromError(err)
	assert.Equal(t, codes.ResourceExhausted, st.Code())

	// An existing key must still be writable at the cap - otherwise a plugin
	// that legitimately filled its store could never update anything again.
	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "k0", Value: "v2"})
	require.NoError(t, err)
}

func TestHostSetConfig_NilConfigMap(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("plg-2")

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "k", Value: "v"})
	require.NoError(t, err)

	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "k"})
	require.NoError(t, err)
	assert.True(t, resp.Found)
	assert.Equal(t, "v", resp.Value)
}

func TestHostSetConfig_PluginNotFound(t *testing.T) {
	h := newTestHostServer()
	ctx := ctxWithPluginID("unknown-plugin")

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "k", Value: "v"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.NotFound, st.Code())
}

func TestHostSetConfig_UpdateError(t *testing.T) {
	store := &fakeConfigStore{
		plugins:   map[string]*plugindomain.Plugin{"plg-1": {ID: "plg-1", Config: map[string]any{}}},
		updateErr: errors.New("write failed"),
	}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	_, err := h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "k", Value: "v"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Internal, st.Code())
}

// nilItemMediaQuerier simulates a repo returning a nil item with a nil error,
// a contract violation GetByID's error-based callers don't guard against on
// their own - GetMediaItem must not panic dereferencing the result.
type nilItemMediaQuerier struct{}

func (nilItemMediaQuerier) GetByID(_ context.Context, _ shared.MediaItemID) (*library.MediaItem, error) {
	return nil, nil
}

func (nilItemMediaQuerier) List(_ context.Context, _ library.ListMediaItemsFilter) ([]*library.MediaItem, error) {
	return nil, nil
}

func (nilItemMediaQuerier) Count(_ context.Context, _ library.ListMediaItemsFilter) (int, error) {
	return 0, nil
}

func TestHostGetMediaItem_NilItemNilError_NotFoundNotPanic(t *testing.T) {
	h := NewHostServer(nilItemMediaQuerier{}, &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{}}, &fakeEventBus{}, &fakePluginLogger{}, nil)
	ctx := ctxWithPluginID("plg-1")

	assert.NotPanics(t, func() {
		_, err := h.GetMediaItem(ctx, &pluginv1.GetMediaItemRequest{Id: "m1"})
		require.Error(t, err)
		st, ok := status.FromError(err)
		require.True(t, ok)
		assert.Equal(t, codes.NotFound, st.Code())
	})
}

// --- pluginEmittedEvent ---

func TestPluginEmittedEvent_EventName(t *testing.T) {
	e := pluginEmittedEvent{pluginID: "p1", eventType: "scan.complete"}
	assert.Equal(t, "plugin.event.scan.complete", e.EventName())
}

// --- PluginHostSockPath ---

func TestPluginHostSockPath(t *testing.T) {
	assert.Equal(t, "/tmp/evey/plugins/plg-foo/host.sock", PluginHostSockPath("plg-foo"))
}

// --- Data store RPCs ---

type fakeDataRepo struct {
	mu sync.Mutex
	m  map[string]string // "pluginID\x00userID\x00key" -> value
}

func newFakeDataRepo() *fakeDataRepo { return &fakeDataRepo{m: map[string]string{}} }

func (f *fakeDataRepo) k(p, u, pr, key string) string {
	return p + "\x00" + u + "\x00" + pr + "\x00" + key
}

func (f *fakeDataRepo) Get(_ context.Context, p, u, pr, key string) (*plugindomain.PluginDataEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.m[f.k(p, u, pr, key)]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &plugindomain.PluginDataEntry{PluginID: p, UserID: u, ProfileID: pr, Key: key, Value: v}, nil
}

func (f *fakeDataRepo) Set(_ context.Context, p, u, pr, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[f.k(p, u, pr, key)] = value
	return nil
}

func (f *fakeDataRepo) Delete(_ context.Context, p, u, pr, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, f.k(p, u, pr, key))
	return nil
}

func (f *fakeDataRepo) List(_ context.Context, p, u, pr string) ([]*plugindomain.PluginDataEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*plugindomain.PluginDataEntry
	prefix := p + "\x00" + u + "\x00" + pr + "\x00"
	for k, v := range f.m {
		if strings.HasPrefix(k, prefix) {
			out = append(out, &plugindomain.PluginDataEntry{PluginID: p, UserID: u, ProfileID: pr, Key: k[len(prefix):], Value: v})
		}
	}
	return out, nil
}

func (f *fakeDataRepo) Count(_ context.Context, p, u, pr string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	prefix := p + "\x00" + u + "\x00" + pr + "\x00"
	for k := range f.m {
		if strings.HasPrefix(k, prefix) {
			n++
		}
	}
	return n, nil
}

func TestHostDataStore_RoundTrip(t *testing.T) {
	h := newTestHostServer().WithDataStore(newFakeDataRepo())
	ctx := ctxWithPluginID("plg-1")

	// absent
	got, err := h.GetData(ctx, &pluginv1.GetDataRequest{Key: "k"})
	require.NoError(t, err)
	assert.False(t, got.Found)

	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "k", Value: "v"})
	require.NoError(t, err)

	got, err = h.GetData(ctx, &pluginv1.GetDataRequest{Key: "k"})
	require.NoError(t, err)
	assert.True(t, got.Found)
	assert.Equal(t, "v", got.Value)

	keys, err := h.ListDataKeys(ctx, &pluginv1.ListDataKeysRequest{})
	require.NoError(t, err)
	assert.Equal(t, []string{"k"}, keys.Keys)

	_, err = h.DeleteData(ctx, &pluginv1.DeleteDataRequest{Key: "k"})
	require.NoError(t, err)
	got, _ = h.GetData(ctx, &pluginv1.GetDataRequest{Key: "k"})
	assert.False(t, got.Found)
}

func TestHostDataStore_PluginScoped(t *testing.T) {
	repo := newFakeDataRepo()
	h := newTestHostServer().WithDataStore(repo)

	_, err := h.SetData(ctxWithPluginID("plg-1"), &pluginv1.SetDataRequest{Key: "k", Value: "one"})
	require.NoError(t, err)
	_, err = h.SetData(ctxWithPluginID("plg-2"), &pluginv1.SetDataRequest{Key: "k", Value: "two"})
	require.NoError(t, err)

	// plg-2 must never see plg-1's value (id comes from the authenticated ctx).
	got, _ := h.GetData(ctxWithPluginID("plg-2"), &pluginv1.GetDataRequest{Key: "k"})
	assert.Equal(t, "two", got.Value)
	got, _ = h.GetData(ctxWithPluginID("plg-1"), &pluginv1.GetDataRequest{Key: "k"})
	assert.Equal(t, "one", got.Value)
}

// TestHostDataStore_Bounded: SetData needs no permission, so the store's
// growth is capped per value and per number of distinct keys, like SetConfig.
func TestHostDataStore_Bounded(t *testing.T) {
	h := newTestHostServer().WithDataStore(newFakeDataRepo())
	ctx := ctxWithPluginID("plg-1")
	code := func(err error) codes.Code { st, _ := status.FromError(err); return st.Code() }

	_, err := h.SetData(ctx, &pluginv1.SetDataRequest{Key: strings.Repeat("k", plugindomain.MaxPluginDataKeyLen+1), Value: "v"})
	assert.Equal(t, codes.InvalidArgument, code(err), "oversized key")
	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "big", Value: strings.Repeat("v", plugindomain.MaxPluginDataValueLen+1)})
	assert.Equal(t, codes.InvalidArgument, code(err), "oversized value")

	for i := range plugindomain.MaxPluginDataKeys {
		_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: fmt.Sprintf("k%d", i), Value: "v"})
		require.NoError(t, err)
	}
	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "one-too-many", Value: "v"})
	assert.Equal(t, codes.ResourceExhausted, code(err), "key count cap")
	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "k0", Value: "rewritten"})
	require.NoError(t, err, "an existing key stays writable at the cap")
	_, err = h.SetData(ctxWithPluginID("plg-2"), &pluginv1.SetDataRequest{Key: "k", Value: "v"})
	require.NoError(t, err, "the cap is per plugin")
}

// With a viewer grant the data RPCs reach that viewer's prefs, the row a
// web module's bridge writes, and nothing else; a grant that does not
// resolve is refused, never read as the plugin's global row.
func TestHostDataStore_ViewerGrant(t *testing.T) {
	repo := newFakeDataRepo()
	grants := plugindomain.NewViewerGrants(time.Now)
	h := newTestHostServer().WithDataStore(repo).WithViewerGrants(grants)
	ctx := ctxWithPluginID("plg-1")
	code := func(err error) codes.Code { st, _ := status.FromError(err); return st.Code() }
	require.NoError(t, repo.Set(context.Background(), "plg-1", "user-1", "profile-1", "city", "Brest"))
	require.NoError(t, repo.Set(context.Background(), "plg-1", "", "", "city", "Paris"))

	viewer, revoke, err := grants.Issue("plg-1", "user-1", "profile-1", time.Minute)
	require.NoError(t, err)
	got, err := h.GetData(ctx, &pluginv1.GetDataRequest{Key: "city", Viewer: viewer})
	require.NoError(t, err)
	assert.Equal(t, "Brest", got.Value, "the viewer's prefs")
	got, err = h.GetData(ctx, &pluginv1.GetDataRequest{Key: "city"})
	require.NoError(t, err)
	assert.Equal(t, "Paris", got.Value, "without a grant, the plugin's own row")

	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "units", Value: "fahrenheit", Viewer: viewer})
	require.NoError(t, err)
	e, err := repo.Get(context.Background(), "plg-1", "user-1", "profile-1", "units")
	require.NoError(t, err)
	assert.Equal(t, "fahrenheit", e.Value)
	keys, err := h.ListDataKeys(ctx, &pluginv1.ListDataKeysRequest{Viewer: viewer})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"city", "units"}, keys.Keys)
	_, err = h.DeleteData(ctx, &pluginv1.DeleteDataRequest{Key: "units", Viewer: viewer})
	require.NoError(t, err)

	_, err = h.GetData(ctxWithPluginID("plg-2"), &pluginv1.GetDataRequest{Key: "city", Viewer: viewer})
	assert.Equal(t, codes.PermissionDenied, code(err), "another plugin's grant")
	_, err = h.SetData(ctx, &pluginv1.SetDataRequest{Key: "city", Value: "x", Viewer: "made-up"})
	assert.Equal(t, codes.PermissionDenied, code(err), "an unknown grant")
	revoke()
	_, err = h.GetData(ctx, &pluginv1.GetDataRequest{Key: "city", Viewer: viewer})
	assert.Equal(t, codes.PermissionDenied, code(err), "a revoked grant")
	_, err = newTestHostServer().WithDataStore(repo).GetData(ctx, &pluginv1.GetDataRequest{Key: "city", Viewer: viewer})
	assert.Equal(t, codes.PermissionDenied, code(err), "a server without grants")
	got, _ = h.GetData(ctx, &pluginv1.GetDataRequest{Key: "city"})
	assert.Equal(t, "Paris", got.Value, "the global row is untouched")
}

func TestHostDataStore_Unimplemented(t *testing.T) {
	h := newTestHostServer() // no data store wired
	_, err := h.GetData(ctxWithPluginID("plg-1"), &pluginv1.GetDataRequest{Key: "k"})
	require.Error(t, err)
	st, _ := status.FromError(err)
	assert.Equal(t, codes.Unimplemented, st.Code())
}

// --- Panic recovery ---

// panickyMediaQuerier simulates a handler dependency blowing up mid-call -
// the kind of bug that, on the plugin host's socket, would otherwise take
// down the whole Evey process since it's the only gRPC surface reachable
// by third-party (plugin) code.
type panickyMediaQuerier struct{}

func (panickyMediaQuerier) GetByID(_ context.Context, _ shared.MediaItemID) (*library.MediaItem, error) {
	panic("boom")
}

func (panickyMediaQuerier) List(_ context.Context, _ library.ListMediaItemsFilter) ([]*library.MediaItem, error) {
	return nil, nil
}

func (panickyMediaQuerier) Count(_ context.Context, _ library.ListMediaItemsFilter) (int, error) {
	return 0, nil
}

// TestHostServer_PanicRecovered_ServerSurvives drives a real HostService RPC
// over the per-plugin Unix socket (auth + ratelimit + handler chain, exactly
// as a plugin process would) into a handler whose dependency panics. It
// proves RecoveryUnary turns that into codes.Internal instead of crashing
// the listener - and that a follow-up RPC on the same server still works.
func TestHostServer_PanicRecovered_ServerSurvives(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "plugins"), 0o755))

	h := NewHostServer(
		panickyMediaQuerier{},
		&fakeConfigStore{plugins: map[string]*plugindomain.Plugin{"plg-panic": {ID: "plg-panic"}}},
		&fakeEventBus{},
		&fakePluginLogger{},
		nil,
	)
	t.Cleanup(h.Stop)

	sockPath, err := h.RegisterPlugin("plg-panic")
	require.NoError(t, err)
	defer h.UnregisterPlugin("plg-panic")
	h.SetExpectedPID("plg-panic", int32(os.Getpid()))

	_, client := dialPluginSock(t, sockPath)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err = client.GetMediaItem(ctx, &pluginv1.GetMediaItemRequest{Id: "m1"})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	assert.Equal(t, codes.Internal, st.Code())

	// The server (and its process) must survive: a follow-up RPC on the same
	// gRPC server still gets a normal response rather than a broken pipe.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	_, err = client.GetConfig(ctx2, &pluginv1.GetConfigRequest{Key: "k"})
	require.NoError(t, err)
}

// UpdateMetadata needs no request from the server, so what a plugin stores is
// bounded like its key/value store: locales per item, texts and bytes per
// plugin. Replacing a locale it already gave stays possible at the bound.
func TestHostUpdateMetadataQuotas(t *testing.T) {
	h, texts := newMetadataHostServer()
	ctx := ctxWithPluginID("plg-meta")
	h.mediaItems.(*fakeMediaQuerier).items["m1"] = &library.MediaItem{ID: "m1", Type: library.MovieItem}
	put := func(locale, overview string) error {
		_, err := h.UpdateMetadata(ctx, &pluginv1.UpdateMetadataRequest{
			MediaItemId: "m1", Fields: map[string]string{"locale": locale, "overview": overview},
		})
		return err
	}
	letters := "abcdefghijklmnop"
	for i := range library.MaxPluginTextLocalesPerItem {
		require.NoError(t, put("z"+string(letters[i]), "texte"))
	}
	assert.Equal(t, codes.ResourceExhausted, status.Code(put("yy", "texte")), "one locale too many")
	require.NoError(t, put("za", "corrigé"), "a locale already given stays replaceable")
	require.NoError(t, put("zb", ""), "removing never needs room")
	require.NoError(t, put("yy", "texte"), "a removed locale frees its place")

	texts.base = library.PluginTextUsage{Rows: library.MaxPluginTextRows}
	assert.Equal(t, codes.ResourceExhausted, status.Code(put("xx", "texte")), "rows per plugin")
	texts.base = library.PluginTextUsage{}
	cur, _ := texts.Usage(context.Background(), "plg-meta", "m1", "zc")
	texts.base = library.PluginTextUsage{Bytes: library.MaxPluginTextBytes - cur.Bytes - 3} // room for 3 bytes
	assert.Equal(t, codes.ResourceExhausted, status.Code(put("zc", "texte")), "bytes per plugin")
	require.NoError(t, put("zc", "ok"))
}
