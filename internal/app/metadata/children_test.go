package metadata

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domainlib "github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// cappedLister serves at most one page, as the Postgres repository does.
type cappedLister struct{ *libfakes.FakeMediaItemStore }

func (c cappedLister) List(ctx context.Context, f domainlib.ListMediaItemsFilter) ([]*domainlib.MediaItem, error) {
	items, err := c.FakeMediaItemStore.List(ctx, f)
	if len(items) > childrenPage {
		items = items[:childrenPage]
	}
	return items, err
}

func TestListChildren_ReadsPastTheFirstPage(t *testing.T) {
	ctx := context.Background()
	store := libfakes.NewFakeMediaItemStore()
	for i := range childrenPage + 3 {
		require.NoError(t, store.Create(ctx, &domainlib.MediaItem{
			ID: shared.MediaItemID(fmt.Sprintf("e%04d", i)), Type: domainlib.Episode, ParentID: "s1", Title: "Ep"}))
	}
	got, err := listChildren(ctx, cappedLister{store}, "s1", domainlib.Episode)
	require.NoError(t, err)
	assert.Len(t, got, childrenPage+3)
}

// A sweep reads its items long before their turn: an edit made in between is
// kept, only what the provider answers for is written.
func TestAutoEnrichAll_KeepsAnEditMadeSinceTheListWasRead(t *testing.T) {
	ctx := context.Background()
	e, _, _, _, items, _ := newTestEnricher(&fakeProvider{name: "tmdb"}, nil, nil)
	read := time.Now().Add(-time.Hour)
	listed := &domainlib.MediaItem{ID: "m1", Type: domainlib.MovieItem, Title: "Film", ScanTitle: "Film", UpdatedAt: read,
		Catalog: &domainlib.MediaCatalog{ProviderIDs: map[string]string{"tmdb": "42"}}}
	stored := *listed
	stored.Tagline, stored.UpdatedAt = "Edited since", read.Add(time.Minute)
	require.NoError(t, items.Create(ctx, &stored))

	assert.True(t, e.reloadChanged(ctx, listed))
	assert.Equal(t, "Edited since", listed.Tagline)
	assert.False(t, e.reloadChanged(ctx, listed), "up to date now")
}
