package grpcapi

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	mkvfakes "github.com/eveyproject/evey/internal/domain/mkv/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A library on disk with two films, a series and a film outside its folders.
func newTrashBatchHandler(t *testing.T) (*adminMediaHandler, string, func(action string) int) {
	t.Helper()
	root := t.TempDir()
	libQuery := libfakes.NewFakeLibraryQueryRepo()
	libQuery.Seed(&library.Library{ID: "lib1", Name: "Films", Type: "movie", Paths: []string{root}})
	items := libfakes.NewFakeMediaItemCommandRepo()
	libCmd := applibrary.NewCommandService(
		libfakes.NewFakeLibraryCommandRepo(), libQuery, items,
		libfakes.NewFakeMediaStreamRepository(), libfakes.NewFakePersonRepository(), libfakes.NewFakeMediaPersonRepository(),
		libfakes.NewFakeFileScanner(), libfakes.NewFakeStreamProber(), libfakes.NewFakeSearchIndex(), sharedfakes.NewFakeEventBus(),
		libfakes.NewFakeChapterRepository(), mkvfakes.NewFakeContainerReader(),
		libfakes.NewFakeTrickplayRepository(), libfakes.NewFakeTrickplayGenerator(), t.TempDir(), sharedfakes.NewFakeServerConfigRepository(),
	)
	ctx := context.Background()
	for id, name := range map[string]string{"m1": "Dune.mkv", "m2": "Heat.mkv"} {
		p := filepath.Join(root, "films", name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("film"), 0o640))
		require.NoError(t, items.Create(ctx, &library.MediaItem{ID: shared.MediaItemID(id), LibraryID: "lib1", Type: library.MovieItem,
			Title: name, File: &library.MediaFile{Path: p, Size: 4}}))
	}
	require.NoError(t, items.Create(ctx, &library.MediaItem{ID: "s1", LibraryID: "lib1", Type: library.Series, Title: "Show"}))
	require.NoError(t, items.Create(ctx, &library.MediaItem{ID: "out", LibraryID: "lib1", Type: library.MovieItem, Title: "Stray",
		File: &library.MediaFile{Path: "/elsewhere/secret/Stray.mkv", Size: 5}}))
	d, repo := newAuditedMediaHandler(t)
	d.libCmd = libCmd
	return d, root, func(action string) int { return len(auditEntries(t, repo, action)) }
}

func TestAdminMedia_TrashBatchRPCsAreAdminOnly(t *testing.T) {
	roles := interceptors.DefaultRBACConfig().MethodRoles
	for _, m := range []string{"PreviewTrashMedia", "TrashMediaItems", "RestoreTrashedMediaBatch"} {
		assert.Equal(t, interceptors.RoleAdmin, roles["/evey.v1.AdminMediaService/"+m], m)
	}
}

func TestPreviewTrashMedia_DescribesEachIDAndMovesNothing(t *testing.T) {
	d, root, audits := newTrashBatchHandler(t)
	resp, err := d.PreviewTrashMedia(ctxWithClaims("adm-1", "prf-adm", true),
		&eveyv1.PreviewTrashMediaRequest{Ids: []string{"m1", "ghost", "s1", "out"}})
	require.NoError(t, err)
	require.Len(t, resp.Items, 4)
	assert.Equal(t, "ok", resp.Items[0].State)
	assert.Equal(t, filepath.Join(root, "films", "Dune.mkv"), resp.Items[0].FilePath)
	assert.Equal(t, int64(4), resp.Items[0].FileSize)
	assert.Equal(t, "not_found", resp.Items[1].State)
	assert.Equal(t, "no_file", resp.Items[2].State)
	assert.Equal(t, "outside_library", resp.Items[3].State)
	_, statErr := os.Stat(filepath.Join(root, "films", "Dune.mkv"))
	require.NoError(t, statErr)
	assert.Zero(t, audits("trash_media_items"))
}

func TestTrashMediaItems_ReportsEachItemAndAuditsTheCallOnce(t *testing.T) {
	d, root, audits := newTrashBatchHandler(t)
	resp, err := d.TrashMediaItems(ctxWithClaims("adm-1", "prf-adm", true),
		&eveyv1.TrashMediaItemsRequest{Ids: []string{"m1", "s1", "ghost", "out", "m2"}})
	require.NoError(t, err)
	require.Len(t, resp.Trashed, 2)
	assert.Equal(t, "m1", resp.Trashed[0].Id)
	assert.Equal(t, filepath.Join(root, applibrary.TrashDirName, "films", "Dune.mkv"), resp.Trashed[0].TrashedPath)
	assert.Equal(t, "m2", resp.Trashed[1].Id)
	failed := map[string]string{}
	for _, f := range resp.Failed {
		failed[f.Id] = f.Message
	}
	assert.Equal(t, map[string]string{
		"s1":    "media item has no file of its own",
		"ghost": "media item not found",
		"out":   "media file is outside its library's folders",
	}, failed, "static messages: never the raw error, which names a path of the host")
	assert.Equal(t, 1, audits("trash_media_items"))
	assert.Zero(t, audits("trash_media_item"))

	// The undo, in one call too.
	back, err := d.RestoreTrashedMediaBatch(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.RestoreTrashedMediaBatchRequest{
		TrashedPaths: []string{resp.Trashed[0].TrashedPath, resp.Trashed[1].TrashedPath, "/etc/passwd"},
	})
	require.NoError(t, err)
	require.Len(t, back.Restored, 2)
	assert.Equal(t, filepath.Join(root, "films", "Dune.mkv"), back.Restored[0].RestoredPath)
	require.Len(t, back.Failed, 1)
	assert.Equal(t, "path is not in a library trash", back.Failed[0].Message)
	assert.Equal(t, 1, audits("restore_trashed_media_batch"))
}

func TestTrashBatchRPCs_RefuseEmptyAndOversizedLists(t *testing.T) {
	d, _, audits := newTrashBatchHandler(t)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	for _, ids := range [][]string{nil, make([]string, 201)} {
		_, err := d.PreviewTrashMedia(ctx, &eveyv1.PreviewTrashMediaRequest{Ids: ids})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = d.TrashMediaItems(ctx, &eveyv1.TrashMediaItemsRequest{Ids: ids})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = d.RestoreTrashedMediaBatch(ctx, &eveyv1.RestoreTrashedMediaBatchRequest{TrashedPaths: ids})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	}
	assert.Zero(t, audits("trash_media_items"))
}
