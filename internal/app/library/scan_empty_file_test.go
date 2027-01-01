package library_test

import (
	"context"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/require"
)

// An empty file is no title: the scan never creates an item for it, so it is
// neither announced, nor listed, nor offered as the next episode.
func TestScanService_EmptyFile_NeverEntersTheCatalogue(t *testing.T) {
	h := newScanHarness()
	h.svc.WithFileSettle(time.Minute)
	lib := &library.Library{ID: "lib-m", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	ctx := context.Background()
	old := time.Now().Add(-2 * time.Hour)
	h.scanner.Results["/movies"] = []library.ScannedFile{
		{Path: "/movies/Film (2020)/Film.2020.1080p.mkv", Size: 500, Fingerprint: "500-1", ModTime: old, Title: "Film", Year: new(2020), Type: library.MovieItem},
		{Path: "/movies/Other (2021)/Other.2021.mkv", Empty: true, Fingerprint: "0-1", ModTime: old, Title: "Other", Year: new(2021), Type: library.MovieItem},
	}
	added, _, err := h.svc.ScanLibrary(ctx, "lib-m")
	require.NoError(t, err)
	require.Equal(t, 1, added)
	movies := itemsByType(h.media, "movie")
	require.Len(t, movies, 1)
	require.Equal(t, "/movies/Film (2020)/Film.2020.1080p.mkv", movies[0].File.Path)
}

// A file already in the catalogue that turns out empty leaves it, although
// the file is still on disk.
func TestScanService_FileTurnedEmpty_LeavesTheCatalogue(t *testing.T) {
	h := newScanHarness()
	h.svc.WithFileSettle(time.Minute)
	lib := &library.Library{ID: "lib-m", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	ctx := context.Background()
	old := time.Now().Add(-2 * time.Hour)
	kept := library.ScannedFile{Path: "/movies/Film (2020)/Film.2020.1080p.mkv", Size: 500, Fingerprint: "500-1", ModTime: old, Title: "Film", Year: new(2020), Type: library.MovieItem}
	gone := "/movies/Other (2021)/Other.2021.mkv"
	h.scanner.Results["/movies"] = []library.ScannedFile{
		kept,
		{Path: gone, Size: 700, Fingerprint: "700-1", ModTime: old, Title: "Other", Year: new(2021), Type: library.MovieItem},
	}
	_, _, err := h.svc.ScanLibrary(ctx, "lib-m")
	require.NoError(t, err)
	require.Len(t, itemsByType(h.media, "movie"), 2)

	h.scanner.ExistingPaths = map[string]bool{gone: true, kept.Path: true}

	// Emptied seconds ago: it may be a copy starting, nothing moves yet.
	h.scanner.Results["/movies"] = []library.ScannedFile{
		kept,
		{Path: gone, Empty: true, Fingerprint: "0-2", ModTime: time.Now().Add(-5 * time.Second), Title: "Other", Year: new(2021), Type: library.MovieItem},
	}
	_, _, err = h.svc.ScanLibrary(ctx, "lib-m")
	require.NoError(t, err)
	require.Len(t, itemsByType(h.media, "movie"), 2, "an empty file just written is a copy that may be starting")

	// Still empty once settled: its item goes.
	h.scanner.Results["/movies"][1].ModTime = old
	_, _, err = h.svc.ScanLibrary(ctx, "lib-m")
	require.NoError(t, err)
	movies := itemsByType(h.media, "movie")
	require.Len(t, movies, 1)
	require.Equal(t, kept.Path, movies[0].File.Path)
}
