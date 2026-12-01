package library

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedBatch adds, beside the fixture's film m1: a second film m2 with its
// streams, a series (a folder, no file) and a film whose file sits outside
// the library's folders.
func seedBatch(t *testing.T, svc *CommandService, items *libfakes.FakeMediaItemCommandRepo, root string) string {
	t.Helper()
	ctx := context.Background()
	second := filepath.Join(root, "films", "Heat.mkv")
	write(t, second, 20)
	year := 1995
	require.NoError(t, items.Create(ctx, &library.MediaItem{ID: "m2", LibraryID: "lib1", Type: library.MovieItem, Title: "Heat",
		Catalog: &library.MediaCatalog{Year: &year}, File: &library.MediaFile{Path: second, Size: 20, Bitrate: 25_000_000}}))
	require.NoError(t, items.Create(ctx, &library.MediaItem{ID: "s1", LibraryID: "lib1", Type: library.Series, Title: "Show"}))
	require.NoError(t, items.Create(ctx, &library.MediaItem{ID: "out", LibraryID: "lib1", Type: library.MovieItem, Title: "Stray",
		File: &library.MediaFile{Path: "/elsewhere/Stray.mkv", Size: 5}}))
	height, six, two := 2160, 6, 2
	pq := "smpte2084"
	require.NoError(t, svc.scan.mediaStreams.CreateBatch(ctx, []*library.MediaStream{
		{ID: "v", MediaItemID: "m2", StreamIndex: 0, StreamType: library.Video, Codec: "hevc", Height: &height, ColorTransfer: &pq},
		{ID: "a1", MediaItemID: "m2", StreamIndex: 1, StreamType: library.Audio, Codec: "aac", Channels: &two},
		{ID: "a2", MediaItemID: "m2", StreamIndex: 2, StreamType: library.Audio, Codec: "eac3", Channels: &six, IsDefault: true},
	}))
	return second
}

func TestPreviewTrash_DescribesEachItemFromTheServersRecords(t *testing.T) {
	root := t.TempDir()
	svc, items, _, video := newTrashSvc(t, root)
	second := seedBatch(t, svc, items, root)

	got, err := svc.PreviewTrash(context.Background(), []string{"m2", "ghost", "s1", "out", "m1", "m2"})

	require.NoError(t, err)
	require.Len(t, got, 5, "the repeated id counts once")
	assert.Equal(t, TrashCandidate{ID: "m2", State: TrashOK, Title: "Heat", Year: 1995, Path: second, Size: 20,
		Height: 2160, VideoCodec: "hevc", HDR: "HDR", Bitrate: 25_000_000, AudioCodec: "eac3", Channels: 6}, got[0])
	assert.Equal(t, TrashCandidate{ID: "ghost", State: TrashNotFound}, got[1])
	assert.Equal(t, TrashNoFile, got[2].State)
	assert.Equal(t, "Show", got[2].Title)
	assert.Equal(t, TrashOutsideLibrary, got[3].State)
	assert.Equal(t, "/elsewhere/Stray.mkv", got[3].Path)
	assert.Equal(t, TrashOK, got[4].State)
	assert.Equal(t, video, got[4].Path)
	assert.True(t, exists(video) && exists(second), "a preview moves nothing")
}

// With the read repo wired the items come from one query, with the same answer.
func TestPreviewTrash_ReadsItemsInOneQueryWhenItCan(t *testing.T) {
	root := t.TempDir()
	svc, items, _, _ := newTrashSvc(t, root)
	seedBatch(t, svc, items, root)
	oneByOne, err := svc.PreviewTrash(context.Background(), []string{"m2", "ghost", "s1", "out", "m1"})
	require.NoError(t, err)

	query := libfakes.NewFakeMediaItemQueryRepo()
	for _, id := range []string{"m1", "m2", "s1", "out"} {
		it, gerr := items.GetByID(context.Background(), shared.MediaItemID(id))
		require.NoError(t, gerr)
		query.Add(it)
	}
	svc.mediaQuery = query
	bulk, err := svc.PreviewTrash(context.Background(), []string{"m2", "ghost", "s1", "out", "m1"})

	require.NoError(t, err)
	assert.Equal(t, oneByOne, bulk)
}

func TestTrashBatch_RefusesEmptyAndOversizedLists(t *testing.T) {
	svc, _, _, _ := newTrashSvc(t, t.TempDir())
	ctx := context.Background()
	tooMany := make([]string, MaxTrashBatch+1)
	for _, ids := range [][]string{nil, tooMany} {
		_, err := svc.PreviewTrash(ctx, ids)
		require.ErrorIs(t, err, ErrTrashBatchSize)
		_, err = svc.TrashMediaItems(ctx, ids)
		require.ErrorIs(t, err, ErrTrashBatchSize)
		_, err = svc.RestoreTrashedFiles(ctx, ids)
		require.ErrorIs(t, err, ErrTrashBatchSize)
	}
}

func TestTrashMediaItems_MovesEachAndGoesOnAfterARefusal(t *testing.T) {
	root := t.TempDir()
	svc, items, _, video := newTrashSvc(t, root)
	second := seedBatch(t, svc, items, root)

	got, err := svc.TrashMediaItems(context.Background(), []string{"s1", "m1", "ghost", "out", "m2", "m1"})

	require.NoError(t, err)
	require.Len(t, got, 5, "the repeated id is moved once")
	require.ErrorIs(t, got[0].Err, ErrTrashNoFile)
	require.NoError(t, got[1].Err)
	assert.Equal(t, filepath.Join(root, TrashDirName, "films", "Dune.mkv"), got[1].Result.TrashedPath)
	require.Error(t, got[2].Err)
	require.ErrorIs(t, got[3].Err, ErrTrashOutsideLibrary)
	require.NoError(t, got[4].Err)
	assert.False(t, exists(video))
	assert.False(t, exists(second))
	assert.True(t, exists(got[4].Result.TrashedPath))
}

func scansStarted(bus *sharedfakes.FakeEventBus) int {
	n := 0
	for _, e := range bus.PublishedEvents() {
		if e.EventName() == "library.scan.started" {
			n++
		}
	}
	return n
}

// Three files back in one library: one scan, not three.
func TestRestoreTrashedFiles_ScansEachLibraryOnce(t *testing.T) {
	root := t.TempDir()
	svc, _, bus, _ := newTrashSvc(t, root)
	trash := filepath.Join(root, TrashDirName)
	var paths []string
	for _, name := range []string{"A.mkv", "B.mkv", "C.mkv"} {
		p := filepath.Join(trash, "back", name)
		write(t, p, 3)
		paths = append(paths, p)
	}
	write(t, filepath.Join(trash, "back", "A.fr.srt"), 1)
	taken := filepath.Join(trash, "films", "Dune.mkv") // its place is occupied by the fixture's film
	write(t, taken, 3)

	got, err := svc.RestoreTrashedFiles(context.Background(), append(paths, taken, "/not/in/a/trash.mkv", paths[0]))

	require.NoError(t, err)
	require.Len(t, got, 5)
	for i, name := range []string{"A.mkv", "B.mkv", "C.mkv"} {
		require.NoError(t, got[i].Err)
		assert.Equal(t, filepath.Join(root, "back", name), got[i].RestoredPath)
		assert.True(t, exists(got[i].RestoredPath))
	}
	assert.True(t, exists(filepath.Join(root, "back", "A.fr.srt")))
	require.ErrorIs(t, got[3].Err, ErrRestoreTaken)
	require.ErrorIs(t, got[4].Err, ErrRestoreNotInTrash)
	assert.True(t, exists(taken), "a refused file stays in the trash")

	waitFor(t, func() bool { return scansStarted(bus) >= 1 })
	// Give a second scan the time to show up if one had been launched.
	waitFor(t, func() bool {
		for _, e := range bus.PublishedEvents() {
			if e.EventName() == "library.scan.completed" {
				return true
			}
		}
		return false
	})
	assert.Equal(t, 1, scansStarted(bus))
}
