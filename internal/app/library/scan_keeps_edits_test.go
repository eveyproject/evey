package library_test

import (
	"context"
	"testing"

	applib "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// proberDuring runs a hook while the file is being probed.
type proberDuring struct {
	library.StreamProber
	during func()
}

func (p proberDuring) ProbeStreams(ctx context.Context, path string) (*library.ProbeResult, error) {
	p.during()
	return p.StreamProber.ProbeStreams(ctx, path)
}

// An edit saved while the scan probes the file stays: the scan writes the file
// it measured, not the copy of the item it read before.
func TestScanService_EditDuringTheProbe_IsKept(t *testing.T) {
	h := newScanHarness()
	ctx := context.Background()
	edited := proberDuring{StreamProber: h.prober, during: func() {
		it, err := h.media.GetByID(ctx, "item-1")
		require.NoError(t, err)
		it.Title, it.Overview = "Edited", "Written by hand"
		require.NoError(t, h.media.Update(ctx, it))
	}}
	h.svc = applib.NewScanService(
		h.libCmd, h.libQuery, h.media, h.streams, h.persons, h.mediaPersons,
		h.scanner, edited, h.search, h.bus,
	)
	lib := &library.Library{ID: "lib-1", Name: "Movies", Type: "movie", Paths: []string{"/m"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	require.NoError(t, h.media.Create(ctx, &library.MediaItem{
		ID: "item-1", LibraryID: "lib-1", Type: library.MovieItem, Title: "Film", ScanTitle: "Film",
		File: &library.MediaFile{Path: "/m/film.mkv", Size: 500, Fingerprint: "fp-old"},
	}))
	h.scanner.Results["/m"] = []library.ScannedFile{{Path: "/m/film.mkv", Size: 1500, Fingerprint: "fp-new", Title: "Film", Type: library.MovieItem}}
	h.prober.Results["/m/film.mkv"] = &library.ProbeResult{Duration: mustProbeDuration(42000), Streams: []*library.MediaStream{
		{StreamIndex: 0, StreamType: library.StreamTypeVideo, Codec: "hevc"},
	}}

	_, _, err := h.svc.ScanLibrary(ctx, "lib-1")
	require.NoError(t, err)

	got, err := h.media.GetByID(ctx, "item-1")
	require.NoError(t, err)
	assert.Equal(t, "Edited", got.Title)
	assert.Equal(t, "Written by hand", got.Overview)
	assert.Equal(t, "fp-new", got.File.Fingerprint)
	assert.Equal(t, int64(42000), got.File.Duration.Milliseconds())
}

// A pass over an unchanged show writes no row: a series or a season holds no
// file, so its fingerprint is never stored and must not be "refreshed".
func TestScanTVShow_UnchangedShow_WritesNothing(t *testing.T) {
	svc, _, libQueryRepo, mediaRepo, scanner, _ := newCmdSvc()
	ctx := context.Background()
	libQueryRepo.Seed(&library.Library{ID: "lib-tv", Name: "TV", Type: "tvshow", Paths: []string{"/tv"}})
	scanner.Results["/tv"] = []library.ScannedFile{
		{Path: "/tv/MyShow/S01/e01.mkv", Size: 500, Fingerprint: "fp", Title: "MyShow", Season: new(1), Episode: new(1), Type: library.Episode},
	}
	_, _, err := svc.ScanLibrary(ctx, "lib-tv")
	require.NoError(t, err)
	// The database keeps no file row for an item without a path.
	for _, it := range append(itemsByType(mediaRepo, "series"), itemsByType(mediaRepo, "season")...) {
		it.File = nil
		require.NoError(t, mediaRepo.Update(ctx, it))
	}
	mediaRepo.UpdatedIDs = nil

	_, _, err = svc.ScanLibrary(ctx, "lib-tv")
	require.NoError(t, err)
	for _, it := range append(itemsByType(mediaRepo, "series"), itemsByType(mediaRepo, "season")...) {
		assert.NotContains(t, mediaRepo.UpdatedIDs, string(it.ID), it.Title)
	}
}
