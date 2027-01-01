package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
)

// The size and date of a track or a photo are corrected alone: its path, its
// hash and what was read from the file stay.
func TestMusicTrackRepo_UpdateFileStat(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	repo := postgres.NewMusicTrackRepository(db)
	ctx := context.Background()

	lib := newTestLibrary("mt-stat")
	lib.Type = "music"
	require.NoError(t, libRepo.Create(ctx, lib))
	track := newTestTrack("mt-stat-1", lib.ID, "Song", "A", "B")
	_, err := repo.Upsert(ctx, track)
	require.NoError(t, err)

	mod := time.Unix(1_700_000_000, 0).UTC()
	require.NoError(t, repo.UpdateFileStat(ctx, "mt-stat-1", 7_000_000, mod))
	got, err := repo.GetByID(ctx, "mt-stat-1")
	require.NoError(t, err)
	assert.Equal(t, int64(7_000_000), got.FileSize)
	assert.True(t, got.ModTime.Equal(mod))
	assert.Equal(t, track.FilePath, got.FilePath)
	assert.Equal(t, track.FileHash, got.FileHash)
	assert.Equal(t, "Song", got.Title)
}

func TestPhotoRepo_UpdateFileStat(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	repo := postgres.NewPhotoRepository(db)
	ctx := context.Background()

	lib := newTestLibrary("ph-stat")
	lib.Type = "photo"
	require.NoError(t, libRepo.Create(ctx, lib))
	before := newTestPhoto("ph-stat-1", lib.ID, "")
	require.NoError(t, repo.Upsert(ctx, before))

	mod := time.Unix(1_700_000_000, 0).UTC()
	require.NoError(t, repo.UpdateFileStat(ctx, "ph-stat-1", 3_000_000, mod))
	got, err := repo.GetByID(ctx, "ph-stat-1")
	require.NoError(t, err)
	assert.Equal(t, int64(3_000_000), got.FileSize)
	assert.True(t, got.ModTime.Equal(mod))
	assert.Equal(t, before.FilePath, got.FilePath)
	assert.Equal(t, before.FileHash, got.FileHash)
}
