package pluginhost

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/app/historyimport"
)

// fakeIngester is a run of one plugin, or none.
type fakeIngester struct {
	running string
	// source, when set, is the running source; another one is refused.
	source    string
	got       []historyimport.Record
	gotPl     []historyimport.Playlist
	gotFrom   string
	gotSource string
}

func (f *fakeIngester) IngestBatch(_ context.Context, pluginID, sourceID string, records []historyimport.Record, playlists []historyimport.Playlist) (historyimport.Counts, error) {
	if pluginID != f.running {
		return historyimport.Counts{}, historyimport.ErrNoImportRunning
	}
	if f.source != "" && sourceID != f.source {
		return historyimport.Counts{}, historyimport.ErrSourceMismatch
	}
	f.gotSource = sourceID
	for _, r := range records {
		if r.Kind != historyimport.KindMovie && r.Kind != historyimport.KindEpisode {
			return historyimport.Counts{}, fmt.Errorf("%w: %q", historyimport.ErrUnknownKind, r.Kind)
		}
	}
	f.got, f.gotPl, f.gotFrom = records, playlists, pluginID
	return historyimport.Counts{Received: len(records), Imported: 1, Unmatched: 2, SkippedUser: 3, Ignored: 4}, nil
}

func TestImportWatchHistory_UnavailableWithoutTheService(t *testing.T) {
	h := newTestHostServer()
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{})
	assert.Equal(t, codes.Unimplemented, status.Code(err))
}

func TestImportWatchHistory_RefusedOutsideARun(t *testing.T) {
	ing := &fakeIngester{running: "plg-other"}
	h := newTestHostServer().WithHistoryImport(ing)
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Records: []*pluginv1.WatchRecord{{Kind: "movie"}},
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Nil(t, ing.got)
}

func TestImportWatchHistory_RefusesOverTheCapAndAnUnknownKind(t *testing.T) {
	ing := &fakeIngester{running: "plg-1"}
	h := newTestHostServer().WithHistoryImport(ing)
	big := make([]*pluginv1.WatchRecord, historyimport.MaxRecordsPerCall+1)
	for i := range big {
		big[i] = &pluginv1.WatchRecord{Kind: "movie"}
	}
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{Records: big})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Records: []*pluginv1.WatchRecord{{Kind: "track"}},
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestImportWatchHistory_HandsTheRecordsOver(t *testing.T) {
	ing := &fakeIngester{running: "plg-1"}
	h := newTestHostServer().WithHistoryImport(ing)
	at := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	resp, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Records: []*pluginv1.WatchRecord{
			{SourceUserId: "u", Kind: "episode", ShowIds: map[string]string{"tvdb": "1"}, Season: 2, Episode: 3, EpisodeEnd: 4,
				Title: "Show", Year: 2001, Played: true, PositionMs: 5, DurationMs: 6, PlayCount: 7, LastPlayedAt: at.In(time.FixedZone("", 2*3600)).Format(time.RFC3339)},
			{SourceUserId: "u", Kind: "movie"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, &pluginv1.ImportWatchHistoryResponse{Imported: 1, Unmatched: 2, SkippedUser: 3, Ignored: 4}, resp)
	assert.Equal(t, "plg-1", ing.gotFrom, "the caller is the plugin of the socket, not one the request names")
	require.Len(t, ing.got, 2)
	ep := ing.got[0]
	assert.Equal(t, historyimport.Record{SourceUserID: "u", Kind: "episode", ShowIDs: map[string]string{"tvdb": "1"}, Season: 2,
		Episode: 3, EpisodeEnd: 4, Title: "Show", Year: 2001, Played: true, PositionMs: 5, DurationMs: 6, PlayCount: 7, LastPlayedAt: at}, ep)
	assert.True(t, ing.got[1].LastPlayedAt.IsZero(), "an unset date stays unknown")
}

func TestImportWatchHistory_ConvertsFilesAndIgnoresABadDate(t *testing.T) {
	ing := &fakeIngester{running: "plg-1"}
	h := newTestHostServer().WithHistoryImport(ing)
	many := make([]*pluginv1.SourceFile, maxSourceFiles+3)
	for i := range many {
		many[i] = &pluginv1.SourceFile{Path: fmt.Sprintf("/m/%d.mkv", i), SizeBytes: 1}
	}
	at := time.Date(2024, 5, 6, 7, 8, 9, 123_000_000, time.UTC)
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Records: []*pluginv1.WatchRecord{
			{SourceUserId: "u", Kind: "movie", LastPlayedAt: "yesterday", PositionMs: 2_000_000_000, Files: []*pluginv1.SourceFile{
				{Path: "/data/Movies/A (2001)/a.mkv", LibraryRelativePath: "A (2001)/a.mkv", SizeBytes: 4_500_000_000},
				{Path: "/data/b.mkv", SizeBytes: 12.5},
				{Path: "/data/c.mkv", SizeBytes: 1 << 54},
				{Path: "/" + strings.Repeat("x", maxSourcePath)},
				{},
			}},
			{SourceUserId: "u", Kind: "movie", LastPlayedAt: at.Format(time.RFC3339Nano), Files: many},
		},
	})
	require.NoError(t, err)
	require.Len(t, ing.got, 2)
	first := ing.got[0]
	assert.True(t, first.LastPlayedAt.IsZero(), "an unparsable date is ignored like an absent one")
	assert.Equal(t, int64(2_000_000_000), first.PositionMs)
	assert.Equal(t, []historyimport.SourceFile{
		{Path: "/data/Movies/A (2001)/a.mkv", RelativePath: "A (2001)/a.mkv", Size: 4_500_000_000},
		{Path: "/data/b.mkv"},
		{Path: "/data/c.mkv"},
	}, first.Files, "a size that is not exact is unknown; a path too long or empty is dropped")
	assert.Equal(t, at, ing.got[1].LastPlayedAt)
	assert.Len(t, ing.got[1].Files, maxSourceFiles)
}

func TestImportWatchHistory_HandsMarksAndPlaylistsOverWithinTheirCaps(t *testing.T) {
	ing := &fakeIngester{running: "plg-1"}
	h := newTestHostServer().WithHistoryImport(ing)
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Records: []*pluginv1.WatchRecord{{SourceUserId: "u", Kind: "movie", Favorite: true, Rating: -1}},
		Playlists: []*pluginv1.SourcePlaylist{{SourceUserId: "u", Id: "pl1", Name: strings.Repeat("n", maxWatchRecordText+10),
			Items: []*pluginv1.WatchRecord{{Kind: "movie", Title: "A", Year: 2001}, {Kind: "episode", Season: 1, Episode: 2}}}},
	})
	require.NoError(t, err)
	require.Len(t, ing.got, 1)
	assert.True(t, ing.got[0].Favorite)
	assert.Equal(t, -1, ing.got[0].Rating)
	require.Len(t, ing.gotPl, 1)
	pl := ing.gotPl[0]
	assert.Equal(t, "u", pl.SourceUserID)
	assert.Len(t, pl.Name, maxWatchRecordText, "the name is bounded like a record's text")
	require.Len(t, pl.Items, 2)
	assert.Equal(t, historyimport.Record{Kind: "movie", Title: "A", Year: 2001}, pl.Items[0])

	tooMany := make([]*pluginv1.SourcePlaylist, historyimport.MaxPlaylistsPerCall+1)
	for i := range tooMany {
		tooMany[i] = &pluginv1.SourcePlaylist{Name: "x"}
	}
	_, err = h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{Playlists: tooMany})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	big := make([]*pluginv1.WatchRecord, historyimport.MaxPlaylistItems+1)
	for i := range big {
		big[i] = &pluginv1.WatchRecord{Kind: "movie"}
	}
	_, err = h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		Playlists: []*pluginv1.SourcePlaylist{{Name: "x", Items: big}},
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

// The mapping (whose Evey profile a source user's history lands in) is the
// administrator's alone: no HostService RPC may write it, nor may a record
// name an Evey user or profile. A new RPC or field here must be judged
// against that.
func TestHostServiceCannotWriteTheHistoryMapping(t *testing.T) {
	svc := pluginv1.File_plugin_v1_plugin_api_proto.Services().ByName("HostService")
	require.NotNil(t, svc)
	methods := svc.Methods()
	var history []string
	for i := range methods.Len() {
		name := string(methods.Get(i).Name())
		lower := strings.ToLower(name)
		assert.NotContains(t, lower, "mapping", name)
		if strings.Contains(lower, "history") || strings.Contains(lower, "import") || strings.Contains(lower, "watch") {
			history = append(history, name)
		}
	}
	assert.Equal(t, []string{"ImportWatchHistory"}, history, "the only history RPC a plugin has sends records")

	var walk func(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool)
	walk = func(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) {
		if seen[md.FullName()] {
			return
		}
		seen[md.FullName()] = true
		fields := md.Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			name := string(f.Name())
			assert.NotContains(t, name, "profile", "%s.%s", md.FullName(), name)
			assert.NotContains(t, name, "mapping", "%s.%s", md.FullName(), name)
			if strings.HasSuffix(name, "user_id") {
				assert.Equal(t, "source_user_id", name, "%s: only the source server's user is named", md.FullName())
			}
			if f.Message() != nil {
				walk(f.Message(), seen)
			}
		}
	}
	m := methods.ByName("ImportWatchHistory")
	walk(m.Input(), map[protoreflect.FullName]bool{})
}

func TestImportWatchHistory_CarriesTheSourceAndRefusesAnother(t *testing.T) {
	ing := &fakeIngester{running: "plg-1", source: "src-living"}
	h := newTestHostServer().WithHistoryImport(ing)
	_, err := h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		SourceId: "src-home", Records: []*pluginv1.WatchRecord{{Kind: "movie"}},
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Contains(t, err.Error(), "source_id")
	assert.Nil(t, ing.got)
	_, err = h.ImportWatchHistory(ctxWithPluginID("plg-1"), &pluginv1.ImportWatchHistoryRequest{
		SourceId: "src-living", Records: []*pluginv1.WatchRecord{{Kind: "movie"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "src-living", ing.gotSource)
}
