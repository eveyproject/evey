package library_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/library"
)

// linkedFilm is a film reached through a symbolic link, as the scan reports
// it: the film's size and date, and the link's own beside them.
func linkedFilm(size int64, mod, linkMod time.Time) library.ScannedFile {
	return library.ScannedFile{
		Path: "/movies/film.mkv", Size: size, ModTime: mod, Fingerprint: "film-" + mod.Format(time.RFC3339),
		LinkSize: 70, LinkModTime: linkMod, Title: "Film", Type: library.MovieItem,
	}
}

func replacedEvents(h *cmdTestHarness) (replaced, added int) {
	for _, e := range h.bus.PublishedEvents() {
		switch ev := e.(type) {
		case library.MediaItemUpdated:
			if ev.Reason == library.UpdateReasonFileReplaced {
				replaced++
			}
		case library.MediaItemAdded:
			added++
		}
	}
	return replaced, added
}

// A row recorded with the size and date of the link its film is reached
// through describes that same film. The scan corrects the description and
// nothing else: no probe, no event that would drop the film's sprites and
// detected segments. A film replaced behind the link is still announced.
func TestScan_RowRecordedAsItsLink_IsDescribedAgainWithoutBeingRemade(t *testing.T) {
	t.Parallel()
	h := newHarness()
	lib := &library.Library{ID: "lib-1", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	filmMod := linkMod.Add(-48 * time.Hour)
	require.NoError(t, h.mediaItems.Create(context.Background(), &library.MediaItem{
		ID: "item-1", LibraryID: "lib-1", Type: library.MovieItem, Title: "Film", Overview: "Already enriched",
		File: &library.MediaFile{Path: "/movies/film.mkv", Size: 70, ModTime: linkMod, Fingerprint: "link",
			StreamProbeVersion: library.StreamProbeVersion, ContainerCheckVersion: library.ContainerCheckVersion},
	}))

	h.scanner.Results["/movies"] = []library.ScannedFile{linkedFilm(4_000_000_000, filmMod, linkMod)}
	for pass := range 2 {
		_, _, err := h.svc.ScanLibrary(context.Background(), "lib-1")
		require.NoError(t, err)
		replaced, added := replacedEvents(h)
		assert.Zero(t, replaced, "pass %d: the film is announced as replaced", pass)
		assert.Zero(t, added, "pass %d: the film is announced as new", pass)
		assert.Zero(t, h.prober.Calls.Load(), "pass %d: the film is probed again", pass)
	}
	got, err := h.mediaItems.GetByID(context.Background(), "item-1")
	require.NoError(t, err)
	assert.Equal(t, int64(4_000_000_000), got.File.Size)
	assert.True(t, got.File.ModTime.Equal(filmMod))
	assert.Equal(t, "film-"+filmMod.Format(time.RFC3339), got.File.Fingerprint)
	assert.Equal(t, []string{"item-1"}, h.mediaItems.AdoptedIDs, "described again once, by the write that takes its sprites and segments along")

	// Another film now sits behind the same link.
	h.scanner.Results["/movies"] = []library.ScannedFile{linkedFilm(6_000_000_000, filmMod.Add(time.Hour), linkMod)}
	_, _, err = h.svc.ScanLibrary(context.Background(), "lib-1")
	require.NoError(t, err)
	replaced, _ := replacedEvents(h)
	assert.Equal(t, 1, replaced, "a film replaced behind its link is not announced")
	assert.Positive(t, h.prober.Calls.Load())
}

// A row that carries neither the link's description nor the film's is a
// replaced film, link or not.
func TestScan_RowUnlikeItsLink_IsAReplacedFile(t *testing.T) {
	t.Parallel()
	h := newHarness()
	lib := &library.Library{ID: "lib-1", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	require.NoError(t, h.mediaItems.Create(context.Background(), &library.MediaItem{
		ID: "item-1", LibraryID: "lib-1", Type: library.MovieItem, Title: "Film", Overview: "Already enriched",
		File: &library.MediaFile{Path: "/movies/film.mkv", Size: 3_000_000_000, ModTime: linkMod, Fingerprint: "older"},
	}))
	h.scanner.Results["/movies"] = []library.ScannedFile{linkedFilm(4_000_000_000, linkMod.Add(-time.Hour), linkMod)}
	_, _, err := h.svc.ScanLibrary(context.Background(), "lib-1")
	require.NoError(t, err)
	replaced, _ := replacedEvents(h)
	assert.Equal(t, 1, replaced)
	assert.Empty(t, h.mediaItems.AdoptedIDs)
}
