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
)

// Two updates of one item cross: the first holds the item row in an open
// transaction with three trailers, the second (one trailer) waits on it. Once
// the first commits, the stored list is the second one's, whole, and not a mix
// of the two.
func TestMediaItemRepo_Update_CrossingWritersKeepOneTrailerList(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, newTestLibrary("cwlib")))
	repo := postgres.NewMediaItemRepository(db)
	uow := postgres.NewTxUnit(db)

	item := newTestMediaItem("cw1", "cwlib")
	require.NoError(t, repo.Create(ctx, item))

	first := *item
	first.Trailers = []library.Trailer{
		{Site: "YouTube", Key: "a0", Type: "Trailer"},
		{Site: "YouTube", Key: "a1", Type: "Teaser"},
		{Site: "YouTube", Key: "a2", Type: "Clip"},
	}
	second := *item
	second.Trailers = []library.Trailer{{Site: "YouTube", Key: "b0", Type: "Trailer"}}

	written := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- uow.Do(ctx, func(txCtx context.Context) error {
			if err := repo.Update(txCtx, &first); err != nil {
				return err
			}
			close(written)
			<-release
			return nil
		})
	}()
	select {
	case <-written:
	case err := <-firstDone:
		t.Fatalf("first update: %v", err)
	}

	secondDone := make(chan error, 1)
	go func() { secondDone <- repo.Update(ctx, &second) }()

	// The second update must be queued on the row lock before the first commits.
	require.Eventually(t, func() bool {
		var waiting int
		_ = db.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%UPDATE media_items%'`).Scan(&waiting)
		return waiting > 0
	}, 10*time.Second, 20*time.Millisecond, "second update never waited on the first")

	close(release)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)

	got, err := repo.GetByID(ctx, item.ID)
	require.NoError(t, err)
	keys := make([]string, 0, len(got.Trailers))
	for _, tr := range got.Trailers {
		keys = append(keys, tr.Key)
	}
	assert.Equal(t, []string{"b0"}, keys, "the last writer's list, not a mix")
}
