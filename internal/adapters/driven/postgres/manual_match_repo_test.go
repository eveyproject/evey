package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
)

func TestManualMatchRepo_MarkClearAndCascade(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	items := postgres.NewMediaItemRepository(db)
	repo := postgres.NewManualMatchRepository(db)

	lib := newTestLibrary("mmlib")
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	item := newTestMediaItem("mmitem", lib.ID)
	require.NoError(t, items.Create(ctx, item))
	id := string(item.ID)

	is := func(want bool) {
		t.Helper()
		got, err := repo.IsManual(ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	is(false)
	require.NoError(t, repo.Mark(ctx, id))
	require.NoError(t, repo.Mark(ctx, id), "a second identification is no error")
	is(true)
	require.NoError(t, items.Update(ctx, item))
	is(true)
	require.NoError(t, repo.Clear(ctx, id))
	is(false)

	require.NoError(t, repo.Mark(ctx, id))
	require.NoError(t, items.Delete(ctx, item.ID))
	is(false)
}
