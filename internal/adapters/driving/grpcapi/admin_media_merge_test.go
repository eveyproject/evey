package grpcapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	mkvfakes "github.com/eveyproject/evey/internal/domain/mkv/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// showScanner reads a path the way the handler tests need: the show is the
// name of the folder above the season folder.
type showScanner struct{ *libfakes.FakeFileScanner }

func (showScanner) PlaceEpisode(path string) library.EpisodePlacement {
	folder := filepath.Dir(filepath.Dir(path))
	return library.EpisodePlacement{Show: filepath.Base(folder), ShowFolder: folder}
}

// A television library with two entries of one show: "Show" holds S01E01,
// "Show bis" holds S01E01 too (a conflict) and S01E02 with a subtitle.
func newMergeHandler(t *testing.T) (*adminMediaHandler, string, *libfakes.FakeMediaItemCommandRepo, func(action string) []map[string]any) {
	t.Helper()
	root := t.TempDir()
	libQuery := libfakes.NewFakeLibraryQueryRepo()
	libQuery.Seed(&library.Library{ID: "lib1", Name: "Series", Type: "tvshow", Paths: []string{root}})
	items := libfakes.NewFakeMediaItemCommandRepo()
	libCmd := applibrary.NewCommandService(
		libfakes.NewFakeLibraryCommandRepo(), libQuery, items,
		libfakes.NewFakeMediaStreamRepository(), libfakes.NewFakePersonRepository(), libfakes.NewFakeMediaPersonRepository(),
		showScanner{libfakes.NewFakeFileScanner()}, libfakes.NewFakeStreamProber(), libfakes.NewFakeSearchIndex(), sharedfakes.NewFakeEventBus(),
		libfakes.NewFakeChapterRepository(), mkvfakes.NewFakeContainerReader(),
		libfakes.NewFakeTrickplayRepository(), libfakes.NewFakeTrickplayGenerator(), t.TempDir(), sharedfakes.NewFakeServerConfigRepository(),
	)
	ctx := context.Background()
	year := 2024
	add := func(it *library.MediaItem) {
		it.LibraryID = "lib1"
		require.NoError(t, items.Create(ctx, it))
	}
	for id, title := range map[string]string{"tgt": "Show", "src": "Show bis"} {
		add(&library.MediaItem{ID: shared.MediaItemID(id), Type: library.Series, Title: "Show", ScanTitle: title,
			Catalog: &library.MediaCatalog{Year: &year, ProviderIDs: map[string]string{"tmdb": "42"}}})
		one := 1
		add(&library.MediaItem{ID: shared.MediaItemID(id + "-s1"), Type: library.Season, ParentID: id, Title: "Season 1", IndexNumber: &one})
	}
	episode := func(id, season string, n int, path string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("episode"), 0o640))
		add(&library.MediaItem{ID: shared.MediaItemID(id), Type: library.Episode, ParentID: season, Title: id, IndexNumber: &n,
			File: &library.MediaFile{Path: path, Size: 7}})
	}
	episode("t1", "tgt-s1", 1, filepath.Join(root, "Show", "S01", "e01.mkv"))
	episode("e1", "src-s1", 1, filepath.Join(root, "Show bis", "S01", "e01.mkv"))
	episode("e2", "src-s1", 2, filepath.Join(root, "Show bis", "S01", "e02.mkv"))
	require.NoError(t, os.WriteFile(filepath.Join(root, "Show bis", "S01", "e02.fr.srt"), []byte("s"), 0o640))
	add(&library.MediaItem{ID: "film", Type: library.MovieItem, Title: "Film"})
	d, repo := newAuditedMediaHandler(t)
	d.libCmd = libCmd
	return d, root, items, func(action string) []map[string]any {
		var out []map[string]any
		for _, e := range auditEntries(t, repo, action) {
			out = append(out, e.Details)
		}
		return out
	}
}

func TestAdminMedia_MergeRPCsAreAdminOnly(t *testing.T) {
	roles := interceptors.DefaultRBACConfig().MethodRoles
	for _, m := range []string{"PreviewMergeSeries", "MergeSeries"} {
		assert.Equal(t, interceptors.RoleAdmin, roles["/evey.v1.AdminMediaService/"+m], m)
	}
}

func TestPreviewMergeSeries_DescribesBothSidesAndEachEpisode(t *testing.T) {
	d, root, _, audits := newMergeHandler(t)
	resp, err := d.PreviewMergeSeries(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.MergeSeriesRequest{SourceId: "src", TargetId: "tgt"})
	require.NoError(t, err)
	assert.Equal(t, "ok", resp.State)
	assert.Equal(t, "lib1", resp.LibraryId)
	assert.Equal(t, &eveyv1.SeriesMergeSide{Id: "src", Title: "Show", Year: 2024, Folder: filepath.Join(root, "Show bis"), Episodes: 2}, resp.Source)
	assert.Equal(t, &eveyv1.SeriesMergeSide{Id: "tgt", Title: "Show", Year: 2024, Folder: filepath.Join(root, "Show"), Episodes: 1}, resp.Target)
	require.Len(t, resp.Moves, 2)
	assert.Equal(t, &eveyv1.SeriesMergeMove{EpisodeId: "e1", Season: 1, Episode: 1, FromPath: filepath.Join(root, "Show bis", "S01", "e01.mkv"),
		Size: 7, State: "conflict_episode"}, resp.Moves[0])
	assert.Equal(t, &eveyv1.SeriesMergeMove{EpisodeId: "e2", Season: 1, Episode: 2, FromPath: filepath.Join(root, "Show bis", "S01", "e02.mkv"),
		ToPath: filepath.Join(root, "Show", "S01", "e02.mkv"), Size: 7, Companions: 1, State: "ok"}, resp.Moves[1])
	_, statErr := os.Stat(filepath.Join(root, "Show bis", "S01", "e02.mkv"))
	require.NoError(t, statErr, "a preview moves nothing")
	assert.Empty(t, audits("merge_series"))

	refused, err := d.PreviewMergeSeries(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.MergeSeriesRequest{SourceId: "film", TargetId: "tgt"})
	require.NoError(t, err, "a pair that cannot be merged is an answer, not an error")
	assert.Equal(t, "not_series", refused.State)
	assert.Empty(t, refused.LibraryId)
	assert.Empty(t, refused.Moves)
}

func TestMergeSeries_ReportsEachEpisodeAndAuditsTheCallOnce(t *testing.T) {
	d, root, items, audits := newMergeHandler(t)
	resp, err := d.MergeSeries(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.MergeSeriesRequest{SourceId: "src", TargetId: "tgt"})
	require.NoError(t, err)
	to := filepath.Join(root, "Show", "S01", "e02.mkv")
	require.Len(t, resp.Moved, 1)
	assert.Equal(t, "e2", resp.Moved[0].EpisodeId)
	assert.Equal(t, to, resp.Moved[0].ToPath)
	require.Len(t, resp.Skipped, 1)
	assert.Equal(t, "conflict_episode", resp.Skipped[0].State)
	assert.Empty(t, resp.Failed)
	assert.False(t, resp.SourceRemoved)
	_, statErr := os.Stat(to)
	require.NoError(t, statErr)
	moved, err := items.GetByID(context.Background(), "e2")
	require.NoError(t, err)
	assert.Equal(t, "tgt-s1", moved.ParentID)

	rows := audits("merge_series")
	require.Len(t, rows, 1)
	assert.EqualValues(t, 1, rows[0]["moved"])
	assert.EqualValues(t, 1, rows[0]["skipped"])
	assert.EqualValues(t, 0, rows[0]["failed"])
	assert.Equal(t, "src", rows[0]["source_id"])
	assert.Equal(t, false, rows[0]["source_removed"])
}

func TestMergeSeries_AFailedEpisodeIsWordedWithoutTheRawError(t *testing.T) {
	d, root, items, audits := newMergeHandler(t)
	items.ErrUpdate = errors.New("pq: connection to 10.0.0.5 refused")
	resp, err := d.MergeSeries(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.MergeSeriesRequest{SourceId: "src", TargetId: "tgt"})
	require.NoError(t, err)
	require.Len(t, resp.Failed, 1)
	assert.Equal(t, "e2", resp.Failed[0].EpisodeId)
	assert.Equal(t, filepath.Join(root, "Show bis", "S01", "e02.mkv"), resp.Failed[0].FromPath)
	assert.Equal(t, "errors.media.merge_failed_entry", resp.Failed[0].Message, "the key: this handler has no catalogue loaded")
	assert.Empty(t, resp.Moved)
	_, statErr := os.Stat(filepath.Join(root, "Show bis", "S01", "e02.mkv"))
	require.NoError(t, statErr, "the file is back")
	require.Len(t, audits("merge_series"), 1)
}

func TestMergeSeries_RefusalsCarryACodeAndAKey(t *testing.T) {
	d, _, _, audits := newMergeHandler(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	for _, c := range []struct {
		source, target string
		code           codes.Code
		key            string
	}{
		{"ghost", "tgt", codes.NotFound, "errors.media.merge_not_found"},
		{"film", "tgt", codes.FailedPrecondition, "errors.media.merge_not_series"},
		{"src", "src", codes.FailedPrecondition, "errors.media.merge_same_entry"},
		{"", "tgt", codes.InvalidArgument, "errors.media.merge_ids_required"},
		{"src", "", codes.InvalidArgument, "errors.media.merge_ids_required"},
		{strings.Repeat("a", 65), "tgt", codes.InvalidArgument, "errors.media.merge_ids_required"},
	} {
		_, err := d.MergeSeries(ctx, &eveyv1.MergeSeriesRequest{SourceId: c.source, TargetId: c.target})
		assert.Equal(t, c.code, status.Code(err), "%q into %q", c.source, c.target)
		assert.Equal(t, c.key, eveyi18n.ErrorKey(err), "%q into %q", c.source, c.target)
	}
	_, err := d.PreviewMergeSeries(ctx, &eveyv1.MergeSeriesRequest{SourceId: "src"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Empty(t, audits("merge_series"), "a refused merge did nothing to record")
}

func TestMergeSeries_Unconfigured(t *testing.T) {
	d := &adminMediaHandler{}
	_, err := d.MergeSeries(context.Background(), &eveyv1.MergeSeriesRequest{SourceId: "a", TargetId: "b"})
	assert.Equal(t, codes.Unimplemented, status.Code(err))
	_, err = d.PreviewMergeSeries(context.Background(), &eveyv1.MergeSeriesRequest{SourceId: "a", TargetId: "b"})
	assert.Equal(t, codes.Unimplemented, status.Code(err))
}
