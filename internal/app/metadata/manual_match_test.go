package metadata

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domainlib "github.com/eveyproject/evey/internal/domain/library"
	domain "github.com/eveyproject/evey/internal/domain/metadata"
	metafakes "github.com/eveyproject/evey/internal/domain/metadata/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// The search answers a namesake, the way it did before the admin corrected it.
func manualMatchFixture(t *testing.T) (*CommandService, *Enricher, *metafakes.FakeManualMatchRepository, func() *domainlib.MediaItem) {
	t.Helper()
	wrong := &domain.MetadataResult{Title: "Namesake", Overview: "wrong", ProviderIDs: map[string]string{"tmdb": "1"}}
	right := &domain.MetadataResult{Title: "Chosen", Overview: "right", ProviderIDs: map[string]string{"tmdb": "2"}}
	primary := &fakeProvider{
		name:          "tmdb",
		searchResults: []domain.MetadataResult{*wrong},
		byID:          map[string]*domain.MetadataResult{"1": wrong, "2": right},
	}
	e, _, _, _, items, _ := newTestEnricher(primary, nil, nil)
	manual := metafakes.NewFakeManualMatchRepository()
	EnricherWithManualMatches(manual)(e)
	svc := NewCommandService(metafakes.NewFakeMetadataOverrideRepository(), metafakes.NewFakeArtworkRepository(),
		metafakes.NewFakeArtworkDownloader(), sharedfakes.NewFakeEventBus(), []domain.MetadataProvider{primary},
		WithEnricher(e, items, items), WithManualMatches(manual))
	require.NoError(t, items.Create(context.Background(), &domainlib.MediaItem{
		ID: "m1", Title: "Namesake", ScanTitle: "Namesake", Type: "movie", Overview: "wrong",
		Catalog: &domainlib.MediaCatalog{ProviderIDs: map[string]string{"tmdb": "1"}},
	}))
	return svc, e, manual, func() *domainlib.MediaItem {
		it, err := items.GetByID(context.Background(), "m1")
		require.NoError(t, err)
		return it
	}
}

func TestForcedRematch_KeepsATitleIdentifiedByHand(t *testing.T) {
	svc, e, _, stored := manualMatchFixture(t)
	ctx := context.Background()
	require.NoError(t, svc.RefreshItemMetadata(ctx, "m1", "2", "movie"))
	require.Equal(t, "2", stored().Catalog.ProviderIDs["tmdb"])

	e.ForceAutoEnrichAll(ctx, []*domainlib.MediaItem{stored()}, slog.Default())
	assert.Equal(t, "2", stored().Catalog.ProviderIDs["tmdb"])
	assert.Equal(t, "right", stored().Overview)
}

func TestForcedRematch_StillSearchesAnAutomaticMatch(t *testing.T) {
	svc, _, manual, _ := manualMatchFixture(t)
	ctx := context.Background()
	// A plain refresh hands the stored id back: it chooses nothing.
	require.NoError(t, svc.RefreshItemMetadata(ctx, "m1", "1", "movie"))
	is, err := manual.IsManual(ctx, "m1")
	require.NoError(t, err)
	assert.False(t, is)
}

func TestRematchOfOneTitle_ForgetsTheManualChoice(t *testing.T) {
	svc, _, manual, stored := manualMatchFixture(t)
	ctx := context.Background()
	require.NoError(t, svc.RefreshItemMetadata(ctx, "m1", "2", "movie"))
	_, err := svc.ResearchMetadata(ctx, "m1")
	require.NoError(t, err)
	is, err := manual.IsManual(ctx, "m1")
	require.NoError(t, err)
	assert.False(t, is)
	assert.Equal(t, "1", stored().Catalog.ProviderIDs["tmdb"])
}

func TestForcedRematch_UnreadableMarkTouchesNothing(t *testing.T) {
	svc, e, manual, stored := manualMatchFixture(t)
	ctx := context.Background()
	require.NoError(t, svc.RefreshItemMetadata(ctx, "m1", "2", "movie"))
	manual.Err = errors.New("down")
	e.ForceAutoEnrichAll(ctx, []*domainlib.MediaItem{stored()}, slog.Default())
	assert.Equal(t, "2", stored().Catalog.ProviderIDs["tmdb"])
}
