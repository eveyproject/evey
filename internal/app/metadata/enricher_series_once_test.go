package metadata

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	domainlib "github.com/eveyproject/evey/internal/domain/library"
	domain "github.com/eveyproject/evey/internal/domain/metadata"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// seriesSearchCounter counts the searches for one title, slow enough that
// concurrent callers overlap.
type seriesSearchCounter struct {
	*fakeProvider
	title string
	n     atomic.Int32
}

func (c *seriesSearchCounter) Search(ctx context.Context, q string, year *int, lang string) ([]domain.MetadataResult, error) {
	if q == c.title {
		c.n.Add(1)
		time.Sleep(50 * time.Millisecond)
	}
	return c.fakeProvider.Search(ctx, q, year, lang)
}

// The seasons and episodes of a series that just arrived each enrich the
// series first. Run in parallel by the enrich workers, they used to enrich it
// once each: as many provider searches, and concurrent writes of the same row
// (prod: a duplicate key on media_trailers_pkey). One enrichment at a time.
func TestAutoEnrich_TheSeriesOfConcurrentSeasonsIsEnrichedOnce(t *testing.T) {
	primary := &seriesSearchCounter{fakeProvider: &fakeProvider{name: "tmdb"}, title: "Show"}
	_, artRepo, personRepo, mpRepo, miRepo, searchIdx := newTestEnricher(&fakeProvider{name: "tmdb"}, nil, nil)
	e := NewEnricher(artRepo, personRepo, mpRepo, miRepo, miRepo, searchIdx, primary, nil, nil, nil)

	series := &domainlib.MediaItem{ID: "series-1", Title: "Show", Type: domainlib.Series}
	miRepo.Create(context.Background(), series)
	var seasons []*domainlib.MediaItem
	for i := 1; i <= 6; i++ {
		n := i
		s := &domainlib.MediaItem{ID: shared.MediaItemID(fmt.Sprintf("season-%d", i)), ParentID: "series-1", Type: domainlib.Season, Title: "S", IndexNumber: &n}
		miRepo.Create(context.Background(), s)
		seasons = append(seasons, s)
	}

	var wg sync.WaitGroup
	for _, s := range seasons {
		wg.Go(func() { e.AutoEnrichItem(context.Background(), s, slog.Default()) })
	}
	wg.Wait()
	assert.Equal(t, int32(1), primary.n.Load(), "the series was searched once per season instead of once")
}

// The series' own queue entry runs next to those of its seasons: it joins the
// same single run instead of searching the provider a second time.
func TestAutoEnrich_TheSeriesAndItsSeasonsTogetherEnrichItOnce(t *testing.T) {
	primary := &seriesSearchCounter{fakeProvider: &fakeProvider{name: "tmdb"}, title: "Show"}
	_, artRepo, personRepo, mpRepo, miRepo, searchIdx := newTestEnricher(&fakeProvider{name: "tmdb"}, nil, nil)
	e := NewEnricher(artRepo, personRepo, mpRepo, miRepo, miRepo, searchIdx, primary, nil, nil, nil)

	series := &domainlib.MediaItem{ID: "series-1", Title: "Show", Type: domainlib.Series}
	miRepo.Create(context.Background(), series)
	items := []*domainlib.MediaItem{series}
	for i := 1; i <= 6; i++ {
		n := i
		s := &domainlib.MediaItem{ID: shared.MediaItemID(fmt.Sprintf("season-%d", i)), ParentID: "series-1", Type: domainlib.Season, Title: "S", IndexNumber: &n}
		miRepo.Create(context.Background(), s)
		items = append(items, s)
	}

	var wg sync.WaitGroup
	for _, it := range items {
		wg.Go(func() { e.AutoEnrichItem(context.Background(), it, slog.Default()) })
	}
	wg.Wait()
	assert.Equal(t, int32(1), primary.n.Load(), "the series' own entry ran a second enrichment next to its seasons'")
}

// A forced refresh of the series is an admin action and always searches.
func TestForceAutoEnrich_TheSeriesStillRuns(t *testing.T) {
	primary := &seriesSearchCounter{fakeProvider: &fakeProvider{name: "tmdb"}, title: "Show"}
	_, artRepo, personRepo, mpRepo, miRepo, searchIdx := newTestEnricher(&fakeProvider{name: "tmdb"}, nil, nil)
	e := NewEnricher(artRepo, personRepo, mpRepo, miRepo, miRepo, searchIdx, primary, nil, nil, nil)

	series := &domainlib.MediaItem{ID: "series-1", Title: "Show", Type: domainlib.Series, Overview: "already"}
	miRepo.Create(context.Background(), series)
	e.ForceAutoEnrichItem(context.Background(), series, slog.Default())
	assert.Equal(t, int32(1), primary.n.Load(), "a forced refresh of an enriched series did not search")
}
