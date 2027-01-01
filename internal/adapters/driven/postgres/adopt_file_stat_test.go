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

// A file described again (the size and date of the film instead of those of
// the link it is reached through) keeps its sprites, its recorded sprite
// failure and its detected segments: they are still the file's own, served
// and counted as done. A replacement afterwards hides them as before, and a
// twin holding the new fingerprint gives it up.
func TestMediaItemRepo_AdoptFileStatKeepsSpritesAndSegments(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	tpRepo := postgres.NewTrickplayRepository(db)
	segRepo := postgres.NewMediaSegmentRepository(db)
	ctx := context.Background()

	lib := newTestLibrary("adopt")
	require.NoError(t, libRepo.Create(ctx, lib))
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	filmMod := linkMod.Add(-48 * time.Hour)
	const filmSize = int64(4_000_000_000)
	item := seedFileItem(t, itemRepo, lib.ID, "adopt-m1", 70, linkMod)
	failed := seedFileItem(t, itemRepo, lib.ID, "adopt-m2", 71, linkMod)
	twin := seedFileItem(t, itemRepo, lib.ID, "adopt-m3", filmSize, filmMod)

	require.NoError(t, tpRepo.Create(ctx, &library.TrickplayManifest{
		ID: "adopt-tp1", MediaItemID: item.ID, ImagePath: "/t/1", AlgoVersion: 1,
		FileSize: 70, ModTime: linkMod, CreatedAt: time.Now(),
	}))
	require.NoError(t, tpRepo.RecordFailure(ctx, failed.ID, 71, linkMod, "unreadable"))
	_, err := segRepo.UpsertUnlessManual(ctx, &library.MediaSegment{MediaItemID: item.ID, Type: "intro", StartMs: 1000, EndMs: 60000, Confidence: 0.9, Source: "phash"})
	require.NoError(t, err)
	require.NoError(t, segRepo.Upsert(ctx, &library.MediaSegment{MediaItemID: item.ID, Type: "end_credits", StartMs: 3000000, EndMs: 3100000, Confidence: 1, Source: "manual"}))

	require.NoError(t, itemRepo.AdoptFileStat(ctx, item.ID, filmSize, filmMod, fingerprintOf(filmSize, filmMod)))
	require.NoError(t, itemRepo.AdoptFileStat(ctx, failed.ID, 5_000_000_000, filmMod, fingerprintOf(5_000_000_000, filmMod)))

	got, err := itemRepo.GetByID(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, filmSize, got.File.Size)
	assert.True(t, got.File.ModTime.Equal(filmMod))
	assert.Equal(t, fingerprintOf(filmSize, filmMod), got.File.Fingerprint)
	other, err := itemRepo.GetByID(ctx, twin.ID)
	require.NoError(t, err)
	assert.Empty(t, other.File.Fingerprint, "the twin still holds the fingerprint")
	assert.Equal(t, filmSize, other.File.Size)

	m, err := tpRepo.GetByMediaItemID(ctx, item.ID)
	require.NoError(t, err, "the sprites are no longer served")
	assert.Equal(t, filmSize, m.FileSize)
	assert.True(t, m.ModTime.Equal(filmMod))
	missing, err := tpRepo.ListMissingMediaItemIDs(ctx, 0)
	require.NoError(t, err)
	assert.NotContains(t, missing, string(item.ID), "the sweep remakes the sprites")
	assert.NotContains(t, missing, string(failed.ID), "the sweep retries a file already known to fail")
	segs, err := segRepo.GetByMediaItemID(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, segs, 2, "the detected segment is hidden")
	for _, s := range segs {
		if s.Source == "phash" {
			assert.Equal(t, fingerprintOf(filmSize, filmMod), s.SourceFingerprint)
		}
	}

	// The film behind the link is replaced.
	item.File = got.File
	replaceFile(t, itemRepo, item, 6_000_000_000, filmMod.Add(time.Hour))
	_, err = tpRepo.GetByMediaItemID(ctx, item.ID)
	require.ErrorIs(t, err, shared.ErrNotFound, "the sprites of the replaced film are served")
	segs, err = segRepo.GetByMediaItemID(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, segs, 1)
	assert.Equal(t, "manual", segs[0].Source)
}
