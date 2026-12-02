package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

func TestTrashRecordRepo_RoundTripAndLifecycle(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	libs := postgres.NewLibraryRepository(db)
	require.NoError(t, libs.Create(ctx, newTestLibrary("trash1")))
	repo := postgres.NewTrashRecordRepository(db)

	_, err := repo.Get(ctx, "/media/trash1/.evey-trash/a.mkv")
	require.ErrorIs(t, err, shared.ErrNotFound)
	none, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, none)

	at := time.Now().UTC().Truncate(time.Millisecond)
	episode := &library.TrashRecord{
		TrashedPath: "/media/trash1/.evey-trash/Show/S02/Show S02E08.mkv", LibraryID: "trash1",
		OriginalPath: "/media/trash1/Show/S02/Show S02E08.mkv", MediaItemID: "ep-8", ItemType: "episode",
		Title: "The Eighth", Year: 2024, SeriesTitle: "Show", Season: 2, Episode: 8, TmdbID: 42, ImdbID: "tt0000042",
		Reason: library.TrashReasonDuplicateEpisode, KeptPath: "/media/trash1/Show bis/S02/Show bis S02E08.mkv",
		TrashedByID: "u-1", TrashedBy: "admin", PluginID: "librarian",
		PosterPath: "/data/trash-posters/abc.jpg", PosterURL: "https://images.example/p.jpg", TrashedAt: at,
	}
	bare := &library.TrashRecord{TrashedPath: "/media/trash1/.evey-trash/a.mkv", LibraryID: "trash1", TrashedAt: at}
	require.NoError(t, repo.Save(ctx, episode))
	require.NoError(t, repo.Save(ctx, bare))

	got, err := repo.Get(ctx, episode.TrashedPath)
	require.NoError(t, err)
	got.TrashedAt = got.TrashedAt.UTC()
	assert.Equal(t, episode, got)

	// The same path trashed again replaces its record.
	again := *bare
	again.Title, again.Reason, again.ItemType = "Again", library.TrashReasonManual, "movie"
	require.NoError(t, repo.Save(ctx, &again))
	all, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2, "one row a path")
	titles := map[string]string{}
	for _, rec := range all {
		titles[rec.TrashedPath] = rec.Title
	}
	assert.Equal(t, map[string]string{bare.TrashedPath: "Again", episode.TrashedPath: "The Eighth"}, titles)

	bad := *bare
	bad.TrashedPath, bad.Reason = "/media/trash1/.evey-trash/b.mkv", "because"
	require.Error(t, repo.Save(ctx, &bad), "a reason the trash does not know is refused by the table too")

	require.NoError(t, repo.Delete(ctx, nil))
	require.NoError(t, repo.Delete(ctx, []string{bare.TrashedPath, "/never/recorded.mkv"}))
	_, err = repo.Get(ctx, bare.TrashedPath)
	require.ErrorIs(t, err, shared.ErrNotFound)

	// The records of a library go with it.
	require.NoError(t, libs.Delete(ctx, "trash1"))
	all, err = repo.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, all)
}

// A saga is shown by its first owned film by release date, among the
// libraries asked for only.
func TestCatalogRepo_SagaPosterItems(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	libs := postgres.NewLibraryRepository(db)
	items := postgres.NewMediaItemRepository(db)
	cols := postgres.NewCollectionRepository(db)
	repo := postgres.NewCatalogRepo(db)
	require.NoError(t, libs.Create(ctx, newTestLibrary("saga-a")))
	require.NoError(t, libs.Create(ctx, newTestLibrary("saga-b")))
	mk := func(id, lib string, released *time.Time) {
		it := newTestMediaItem(id, shared.LibraryID(lib))
		it.Title, it.SortTitle = id, id
		it.Catalog.PremiereDate = released
		require.NoError(t, items.Create(ctx, it))
	}
	first, second := time.Date(1976, 11, 21, 0, 0, 0, 0, time.UTC), time.Date(1979, 6, 15, 0, 0, 0, 0, time.UTC)
	mk("a-undated", "saga-a", nil)
	mk("b-second", "saga-b", &second)
	mk("a-first", "saga-a", &first)
	saga := &library.Collection{ID: "c-saga", TmdbID: new(1575), Name: "Saga"}
	require.NoError(t, cols.Upsert(ctx, saga))
	for i, id := range []string{"a-undated", "b-second", "a-first"} {
		require.NoError(t, cols.LinkItem(ctx, saga.ID, id, i))
	}
	local := &library.Collection{ID: "c-local", Name: "Hand made"}
	require.NoError(t, cols.Upsert(ctx, local))
	require.NoError(t, cols.LinkItem(ctx, local.ID, "a-first", 0))

	everywhere, err := repo.SagaPosterItems(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"c-saga": "a-first"}, everywhere, "the first by release date; a collection that is no saga is left out")

	onlyB, err := repo.SagaPosterItems(ctx, []shared.LibraryID{"saga-b"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"c-saga": "b-second"}, onlyB, "never a film of a library that was not asked for")

	nowhere, err := repo.SagaPosterItems(ctx, []shared.LibraryID{"elsewhere"})
	require.NoError(t, err)
	assert.Empty(t, nowhere)
}
