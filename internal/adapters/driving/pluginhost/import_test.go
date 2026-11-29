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
	"google.golang.org/protobuf/types/known/timestamppb"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/app/historyimport"
)

// fakeIngester is a run of one plugin, or none.
type fakeIngester struct {
	running string
	got     []historyimport.Record
	gotFrom string
}

func (f *fakeIngester) Ingest(_ context.Context, pluginID string, records []historyimport.Record) (historyimport.Counts, error) {
	if pluginID != f.running {
		return historyimport.Counts{}, historyimport.ErrNoImportRunning
	}
	for _, r := range records {
		if r.Kind != historyimport.KindMovie && r.Kind != historyimport.KindEpisode {
			return historyimport.Counts{}, fmt.Errorf("%w: %q", historyimport.ErrUnknownKind, r.Kind)
		}
	}
	f.got, f.gotFrom = records, pluginID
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
				Title: "Show", Year: 2001, Played: true, PositionMs: 5, DurationMs: 6, PlayCount: 7, LastPlayedAt: timestamppb.New(at)},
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
