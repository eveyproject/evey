package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/filesystem"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// Run on the HOST (needs a docker socket):
// CGO_ENABLED=0 go test ./cmd/evey/ -run TestFingerprintHousekeeping

// The files of media items that are gone are swept, the others stay.
func TestFingerprintHousekeeping_Prune(t *testing.T) {
	testhelpers.SkipIfNoDocker(t)
	if testing.Short() {
		t.Skip("needs a real Postgres")
	}
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()

	lib := &library.Library{ID: "lib-fp", Name: "Lib", Type: library.Movie, Paths: []string{"/media/fp"}, Enabled: true,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	items := postgres.NewMediaItemRepository(db)
	for _, id := range []string{"ep-1", "ep-2", "ep-3"} {
		require.NoError(t, items.Create(ctx, &library.MediaItem{
			ID: shared.MediaItemID(id), LibraryID: lib.ID, Type: library.MovieItem, Title: id, SortTitle: id,
			Catalog: &library.MediaCatalog{ProviderIDs: map[string]string{}, Genres: []string{}, Studios: []string{}, Tags: []string{}},
		}))
	}

	root := t.TempDir()
	audio := filesystem.NewAudioFingerprintStore(root)
	phash := filesystem.NewPhashFingerprintStore(root)
	for _, id := range []string{"ep-1", "ep-2"} {
		require.NoError(t, audio.Upsert(ctx, &library.IntroAudioFingerprintCacheEntry{
			MediaItemID: id, FileFingerprint: "f", WindowSec: 720, Fingerprint: []uint32{1, 2, 3}, AlgoVersion: 1,
		}))
	}
	require.NoError(t, phash.Upsert(ctx, &library.IntroFingerprintCacheEntry{
		MediaItemID: "ep-3", FileFingerprint: "f3", PhashTiles: []uint64{11, 12}, PhashTimestamps: []int64{100, 200}, AlgoVersion: 2,
	}))

	// A media item deleted afterwards leaves an orphan file; the sweep takes it
	// and keeps the others.
	_, err := db.ExecContext(ctx, `DELETE FROM media_items WHERE id = 'ep-1'`)
	require.NoError(t, err)
	pruneFingerprintOrphans(ctx, db, "audio", audio.MediaItemIDs, audio.Delete)
	pruneFingerprintOrphans(ctx, db, "phash", phash.MediaItemIDs, phash.Delete)
	assert.False(t, audio.Has("ep-1"))
	assert.True(t, audio.Has("ep-2"))
	assert.True(t, phash.Has("ep-3"))
}

// A failed media lookup must not be read as "every media item is gone".
func TestFingerprintHousekeeping_PruneKeepsFilesWhenDatabaseFails(t *testing.T) {
	testhelpers.SkipIfNoDocker(t)
	if testing.Short() {
		t.Skip("needs a real Postgres")
	}
	db, cleanup := testhelpers.StartPostgres(t)
	ctx := context.Background()
	audio := filesystem.NewAudioFingerprintStore(t.TempDir())
	require.NoError(t, audio.Upsert(ctx, &library.IntroAudioFingerprintCacheEntry{
		MediaItemID: "ep-1", WindowSec: 720, Fingerprint: []uint32{1}, AlgoVersion: 1,
	}))
	cleanup()
	pruneFingerprintOrphans(ctx, db, "audio", audio.MediaItemIDs, audio.Delete)
	assert.True(t, audio.Has("ep-1"))
}
