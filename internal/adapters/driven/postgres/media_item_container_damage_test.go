package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/library"
)

// The media-health scan's diagnosis reaches the row by path, with the check
// version, and a clean one clears it.
func TestMediaItemRepo_SetContainerDamage(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo := postgres.NewMediaItemRepository(db)
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, newTestLibrary("cdlib")))
	item := fullItem("cd1", "cdlib", "fp-cd1")
	item.File.ContainerDamagedBytes, item.File.ContainerCheckVersion = 0, 0
	require.NoError(t, repo.Create(ctx, item))

	require.NoError(t, repo.SetContainerDamage(ctx, item.File.Path, 6))
	got, err := repo.GetByID(ctx, item.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 6, got.File.ContainerDamagedBytes)
	assert.Equal(t, library.ContainerCheckVersion, got.File.ContainerCheckVersion)

	require.NoError(t, repo.SetContainerDamage(ctx, item.File.Path, 0))
	got, err = repo.GetByID(ctx, item.ID)
	require.NoError(t, err)
	assert.Zero(t, got.File.ContainerDamagedBytes, "a repaired file is handed over whole again")
}
