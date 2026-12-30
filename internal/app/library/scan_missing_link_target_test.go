package library_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// A film reached through a link whose target does not answer (an unmounted
// disk) stays as it is: seen, so not pruned, and neither probed, nor updated,
// nor announced. It is found unchanged when the target is back, and pruned
// like any file once the link itself is removed.
func TestScan_LinkWhoseTargetIsAbsent_KeepsItsItemUntouched(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newHarness()
	lib := &library.Library{ID: "lib-1", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	h.libQuery.Seed(lib)
	h.libCmd.Seed(lib)
	mod := time.Unix(1_700_000_000, 0).UTC()
	known := func(id, path string, size int64) library.ScannedFile {
		require.NoError(t, h.mediaItems.Create(ctx, &library.MediaItem{
			ID: shared.MediaItemID(id), LibraryID: "lib-1", Type: library.MovieItem, Title: id, Overview: "Already enriched",
			File: &library.MediaFile{Path: path, Size: size, ModTime: mod, Fingerprint: id,
				StreamProbeVersion: library.StreamProbeVersion, ContainerCheckVersion: library.ContainerCheckVersion},
		}))
		return library.ScannedFile{Path: path, Size: size, ModTime: mod, Fingerprint: id, Title: id, Type: library.MovieItem}
	}
	linked := known("linked", "/movies/linked.mkv", 4_000_000_000)
	plain := known("plain", "/movies/plain.mkv", 3_000_000_000)
	before, err := h.mediaItems.GetByID(ctx, "linked")
	require.NoError(t, err)
	untouched := func(step string) {
		t.Helper()
		got, getErr := h.mediaItems.GetByID(ctx, "linked")
		require.NoError(t, getErr, "%s: the film is gone", step)
		assert.Equal(t, before.File, got.File, step)
		for _, e := range h.bus.PublishedEvents() {
			switch ev := e.(type) {
			case library.LibraryScanStarted:
			case library.LibraryScanCompleted:
				assert.Zero(t, ev.ItemsAdded+ev.ItemsUpdated+ev.ItemsRemoved, "%s: the scan reports a change", step)
			default:
				t.Errorf("%s: %T is announced", step, e)
			}
		}
		assert.Empty(t, h.mediaItems.UpdatedIDs, "%s: a row is written", step)
		assert.Empty(t, h.mediaItems.AdoptedIDs, step)
		assert.Zero(t, h.prober.Calls.Load(), "%s: a file is probed", step)
	}

	// The disk behind the link is unmounted: the link is listed, its target is not.
	h.scanner.Results["/movies"] = []library.ScannedFile{{Path: linked.Path, TargetMissing: true}, plain}
	_, _, err = h.svc.ScanLibrary(ctx, "lib-1")
	require.NoError(t, err)
	untouched("target absent")

	// The disk is back.
	h.scanner.Results["/movies"] = []library.ScannedFile{linked, plain}
	_, _, err = h.svc.ScanLibrary(ctx, "lib-1")
	require.NoError(t, err)
	untouched("target back")

	// The link itself is removed.
	h.scanner.Results["/movies"] = []library.ScannedFile{plain}
	h.scanner.ExistingPaths = map[string]bool{plain.Path: true}
	_, _, err = h.svc.ScanLibrary(ctx, "lib-1")
	require.NoError(t, err)
	_, err = h.mediaItems.GetByID(ctx, "linked")
	require.Error(t, err, "a film whose link is removed stays in the library")
	_, err = h.mediaItems.GetByID(ctx, "plain")
	require.NoError(t, err)
}
