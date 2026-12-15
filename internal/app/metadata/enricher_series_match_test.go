package metadata

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domainlib "github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	domain "github.com/eveyproject/evey/internal/domain/metadata"
	metafakes "github.com/eveyproject/evey/internal/domain/metadata/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// imdbCountingProvider counts the IMDb lookups, the rest is fakeProvider's.
type imdbCountingProvider struct {
	*fakeProvider
	lookups atomic.Int32
}

func (c *imdbCountingProvider) LookupByExternalID(ctx context.Context, src, id string) (*domain.MetadataResult, error) {
	c.lookups.Add(1)
	return c.fakeProvider.LookupByExternalID(ctx, src, id)
}

// seriesTree stores a series with the given ids, one season and n episodes
// numbered from 1, and returns the episodes.
func seriesTree(t *testing.T, repo *libfakes.FakeMediaItemStore, ids map[string]string, n int) []*domainlib.MediaItem {
	t.Helper()
	ctx := context.Background()
	seasonNum := 1
	require.NoError(t, repo.Create(ctx, &domainlib.MediaItem{
		ID: "series-1", Title: "Show", Overview: "Series overview", Type: domainlib.Series,
		Catalog: &domainlib.MediaCatalog{ProviderIDs: ids},
	}))
	require.NoError(t, repo.Create(ctx, &domainlib.MediaItem{
		ID: "season-1", ParentID: "series-1", Type: domainlib.Season, Title: "Season 1", IndexNumber: &seasonNum,
	}))
	eps := make([]*domainlib.MediaItem, 0, n)
	for i := 1; i <= n; i++ {
		num := i
		ep := &domainlib.MediaItem{
			ID: shared.MediaItemID("ep-" + string(rune('0'+i))), ParentID: "season-1", Type: domainlib.Episode,
			Title: "Show", IndexNumber: &num,
		}
		require.NoError(t, repo.Create(ctx, ep))
		eps = append(eps, ep)
	}
	return eps
}

func storedSeriesIDs(t *testing.T, repo *libfakes.FakeMediaItemStore) map[string]string {
	t.Helper()
	s, err := repo.GetByID(context.Background(), "series-1")
	require.NoError(t, err)
	if s.Catalog == nil {
		return nil
	}
	return s.Catalog.ProviderIDs
}

func TestAutoEnrichEpisode_SeriesKnownOnlyByIMDBTakesTheProviderID(t *testing.T) {
	primary := &fakeProvider{
		name:          "tmdb",
		lookupResult:  &domain.MetadataResult{ProviderIDs: map[string]string{"tmdb": "500", "imdb": "tt100"}},
		detailResult:  &domain.MetadataResult{Title: "Show", ProviderIDs: map[string]string{"tmdb": "500", "imdb": "tt100"}},
		episodeResult: &domain.MetadataResult{Title: "Pilot", Overview: "First episode"},
	}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	ep := seriesTree(t, repo, map[string]string{"imdb": "tt100"}, 1)[0]

	e.AutoEnrichItem(context.Background(), ep, slog.Default())

	assert.Equal(t, "Pilot", ep.Title)
	assert.Equal(t, "First episode", ep.Overview)
	assert.Equal(t, "500", storedSeriesIDs(t, repo)["tmdb"])
}

func TestAutoEnrichSeason_SeriesKnownOnlyByIMDBTakesTheProviderID(t *testing.T) {
	primary := &fakeProvider{
		name:         "tmdb",
		lookupResult: &domain.MetadataResult{ProviderIDs: map[string]string{"tmdb": "500", "imdb": "tt100"}},
		detailResult: &domain.MetadataResult{Title: "Show", ProviderIDs: map[string]string{"tmdb": "500", "imdb": "tt100"}},
		seasonResult: &domain.MetadataResult{Overview: "First season"},
	}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	seriesTree(t, repo, map[string]string{"imdb": "tt100"}, 0)
	season, err := repo.GetByID(context.Background(), "season-1")
	require.NoError(t, err)

	e.AutoEnrichItem(context.Background(), season, slog.Default())

	assert.Equal(t, "First season", season.Overview)
	assert.Equal(t, "500", storedSeriesIDs(t, repo)["tmdb"])
}

func TestAutoEnrichEpisode_SeriesIDRefusedWhenTheTVRecordNamesAnotherIMDBID(t *testing.T) {
	// The lookup prefers a movie: its id, read as a series, is another work.
	primary := &fakeProvider{
		name:          "tmdb",
		lookupResult:  &domain.MetadataResult{ProviderIDs: map[string]string{"tmdb": "26811", "imdb": "tt100"}},
		detailResult:  &domain.MetadataResult{Title: "Other", ProviderIDs: map[string]string{"tmdb": "26811", "imdb": "tt999"}},
		episodeResult: &domain.MetadataResult{Title: "Pilot", Overview: "First episode"},
	}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	ep := seriesTree(t, repo, map[string]string{"imdb": "tt100"}, 1)[0]

	e.AutoEnrichItem(context.Background(), ep, slog.Default())

	assert.Empty(t, ep.Overview)
	assert.NotContains(t, storedSeriesIDs(t, repo), "tmdb")
}

func TestAutoEnrichEpisode_SeriesIMDBLookupAskedOncePerSeries(t *testing.T) {
	// A series the provider does not know: its episodes ask once between them.
	primary := &imdbCountingProvider{fakeProvider: &fakeProvider{name: "tmdb"}}
	repo := libfakes.NewFakeMediaItemStore()
	e := NewEnricher(metafakes.NewFakeArtworkRepository(), libfakes.NewFakePersonRepository(),
		libfakes.NewFakeMediaPersonRepository(), repo, repo, libfakes.NewFakeSearchIndex(), primary, nil, nil, nil)
	eps := seriesTree(t, repo, map[string]string{"imdb": "tt100"}, 3)

	for _, ep := range eps {
		e.AutoEnrichItem(context.Background(), ep, nil)
	}

	assert.Equal(t, int32(1), primary.lookups.Load())
}

// movieEpisode is an episode that still carries a movie match: its title,
// original title, overview, genres and ids are the movie's.
func movieEpisode(t *testing.T, repo *libfakes.FakeMediaItemStore) *domainlib.MediaItem {
	t.Helper()
	ep := seriesTree(t, repo, map[string]string{"tmdb": "500"}, 1)[0]
	ep.Title, ep.OriginalTitle, ep.Overview, ep.Tagline = "Movie title", "Movie original", "Movie overview", "Movie tagline"
	ep.Catalog = &domainlib.MediaCatalog{
		ProviderIDs: map[string]string{"tmdb": "26811", "imdb": "tt0059125"},
		Genres:      []string{"Horror"},
		Studios:     []string{"Movie studio"},
	}
	require.NoError(t, repo.Update(context.Background(), ep))
	return ep
}

func TestAutoEnrichEpisode_MovieMatchReplacedByTheEpisode(t *testing.T) {
	primary := &fakeProvider{
		name: "tmdb",
		episodeResult: &domain.MetadataResult{
			Title: "Pilot", Overview: "First episode", ProviderIDs: map[string]string{"tmdb": "9001"},
		},
	}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	ep := movieEpisode(t, repo)

	// The daily pass, not forced: the movie's overview must not keep it out.
	e.AutoEnrichItem(context.Background(), ep, slog.Default())

	assert.Equal(t, "Pilot", ep.Title)
	assert.Equal(t, "First episode", ep.Overview)
	assert.Empty(t, ep.OriginalTitle)
	assert.Empty(t, ep.Tagline)
	assert.Empty(t, ep.Catalog.Genres)
	assert.Equal(t, map[string]string{"tmdb": "9001"}, ep.Catalog.ProviderIDs)
}

func TestAutoEnrichEpisode_MovieMatchKeptWhenNoProviderHasTheEpisode(t *testing.T) {
	primary := &fakeProvider{name: "tmdb", episodeErr: errors.New("episode not found")}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	ep := movieEpisode(t, repo)

	e.AutoEnrichItem(context.Background(), ep, slog.Default())

	assert.Equal(t, "Movie title", ep.Title)
	assert.Equal(t, "Movie original", ep.OriginalTitle)
	assert.Equal(t, "26811", ep.Catalog.ProviderIDs["tmdb"])
}

func TestAutoEnrichEpisode_EnrichedEpisodeLeftAloneByTheDailyPass(t *testing.T) {
	primary := &fakeProvider{
		name:          "tmdb",
		episodeResult: &domain.MetadataResult{Title: "Other", Overview: "Other overview"},
	}
	e, _, _, _, repo, _ := newTestEnricher(primary, nil, nil)
	ep := seriesTree(t, repo, map[string]string{"tmdb": "500"}, 1)[0]
	ep.Title, ep.Overview = "Pilot", "First episode"

	e.AutoEnrichItem(context.Background(), ep, slog.Default())

	assert.Equal(t, "Pilot", ep.Title)
	assert.Equal(t, "First episode", ep.Overview)
}
