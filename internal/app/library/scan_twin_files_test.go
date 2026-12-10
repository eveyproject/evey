package library_test

import (
	"context"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// replacedAndAdded counts, from the given event on, the announcements a
// replaced file makes: the update with that reason, and the item published
// as added again.
func replacedAndAdded(bus *sharedfakes.FakeEventBus, from int) (replaced, added int) {
	for _, e := range bus.PublishedEvents()[from:] {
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

func fingerprintHolders(repo *libfakes.FakeMediaItemCommandRepo, fingerprint string) []shared.MediaItemID {
	var out []shared.MediaItemID
	for _, item := range itemsByType(repo, "episode") {
		if item.File != nil && item.File.Fingerprint == fingerprint {
			out = append(out, item.ID)
		}
	}
	return out
}

// A copy of an episode that keeps its size and its mtime shares the
// original's fingerprint, and only one row can hold it. The row left without
// one was read as a replaced file at the next pass and took the fingerprint
// back, so the two rows traded it for ever: one of them re-probed, its
// detected segments dropped and the episode announced as new, at every pass.
func TestScan_TwoEpisodeFilesSharingAFingerprint_AreNotReplacedAtEveryPass(t *testing.T) {
	t.Parallel()
	svc, _, libQueryRepo, mediaRepo, scanner, bus := newCmdSvc()
	libQueryRepo.Seed(&library.Library{ID: "lib-tv", Name: "TV", Type: "tvshow", Paths: []string{"/tv"}})
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	original := "/tv/MyShow/S01/MyShow.S01E01.mkv"
	twin := "/tv/Copy/MyShow/S01/MyShow.S01E01.mkv"
	episode := func(path string) library.ScannedFile {
		return library.ScannedFile{Path: path, Size: 500, ModTime: mtime, Fingerprint: "500-1", Title: "MyShow", Season: new(1), Episode: new(1), Type: library.Episode}
	}
	scanner.Results["/tv"] = []library.ScannedFile{episode(original), episode(twin)}
	scanner.ExistingPaths = map[string]bool{original: true, twin: true}

	_, _, err := svc.ScanLibrary(context.Background(), "lib-tv")
	require.NoError(t, err)
	require.Len(t, itemsByType(mediaRepo, "episode"), 2, "two files side by side are two items")
	require.Len(t, fingerprintHolders(mediaRepo, "500-1"), 1, "one row holds the fingerprint, as the unique index has it")
	settled := len(bus.PublishedEvents())

	for range 4 {
		_, _, err = svc.ScanLibrary(context.Background(), "lib-tv")
		require.NoError(t, err)
	}

	replaced, added := replacedAndAdded(bus, settled)
	assert.Zero(t, replaced, "neither file changed: nothing is a replaced file")
	assert.Zero(t, added, "nothing is announced as new again")
	assert.Len(t, itemsByType(mediaRepo, "episode"), 2)
	assert.Len(t, fingerprintHolders(mediaRepo, "500-1"), 1)
}

// Once the twin is gone the row left without a fingerprint takes it back,
// quietly: the file did not change, so nothing is re-probed or announced.
func TestScan_EpisodeLeftWithoutFingerprint_TakesItBackOnceTheTwinIsGone(t *testing.T) {
	t.Parallel()
	svc, _, libQueryRepo, mediaRepo, scanner, bus := newCmdSvc()
	libQueryRepo.Seed(&library.Library{ID: "lib-tv", Name: "TV", Type: "tvshow", Paths: []string{"/tv"}})
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	original := "/tv/MyShow/S01/MyShow.S01E01.mkv"
	twin := "/tv/Copy/MyShow/S01/MyShow.S01E01.mkv"
	episode := func(path string) library.ScannedFile {
		return library.ScannedFile{Path: path, Size: 500, ModTime: mtime, Fingerprint: "500-1", Title: "MyShow", Season: new(1), Episode: new(1), Type: library.Episode}
	}
	scanner.Results["/tv"] = []library.ScannedFile{episode(original), episode(twin)}
	scanner.ExistingPaths = map[string]bool{original: true, twin: true}
	_, _, err := svc.ScanLibrary(context.Background(), "lib-tv")
	require.NoError(t, err)
	holders := fingerprintHolders(mediaRepo, "500-1")
	require.Len(t, holders, 1)

	// The file whose row holds the fingerprint is the one deleted.
	holder, err := mediaRepo.GetByID(context.Background(), holders[0])
	require.NoError(t, err)
	kept := original
	if holder.File.Path == original {
		kept = twin
	}
	scanner.Results["/tv"] = []library.ScannedFile{episode(kept)}
	scanner.ExistingPaths = map[string]bool{kept: true}
	settled := len(bus.PublishedEvents())

	for range 2 {
		_, _, err = svc.ScanLibrary(context.Background(), "lib-tv")
		require.NoError(t, err)
	}

	episodes := itemsByType(mediaRepo, "episode")
	require.Len(t, episodes, 1, "the deleted file's row is pruned")
	assert.Equal(t, kept, episodes[0].File.Path)
	assert.Equal(t, "500-1", episodes[0].File.Fingerprint, "the surviving row holds the fingerprint again")
	replaced, added := replacedAndAdded(bus, settled)
	assert.Zero(t, replaced, "the surviving file did not change")
	assert.Zero(t, added)
}

// A row without a fingerprint is only trusted as unchanged while the mtime
// agrees: another file of the same size put in its place is still replaced.
func TestScan_EpisodeWithoutFingerprint_ReplacedBySameSizeFile_IsReplaced(t *testing.T) {
	t.Parallel()
	svc, _, libQueryRepo, mediaRepo, scanner, bus := newCmdSvc()
	libQueryRepo.Seed(&library.Library{ID: "lib-tv", Name: "TV", Type: "tvshow", Paths: []string{"/tv"}})
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	path := "/tv/MyShow/S01/MyShow.S01E01.mkv"
	scanner.Results["/tv"] = []library.ScannedFile{
		{Path: path, Size: 500, ModTime: mtime, Fingerprint: "500-1", Title: "MyShow", Season: new(1), Episode: new(1), Type: library.Episode},
	}
	scanner.ExistingPaths = map[string]bool{path: true}
	_, _, err := svc.ScanLibrary(context.Background(), "lib-tv")
	require.NoError(t, err)
	episodes := itemsByType(mediaRepo, "episode")
	require.Len(t, episodes, 1)
	stored := episodes[0]
	stored.File.Fingerprint = ""
	require.NoError(t, mediaRepo.Update(context.Background(), stored))
	settled := len(bus.PublishedEvents())

	scanner.Results["/tv"] = []library.ScannedFile{
		{Path: path, Size: 500, ModTime: mtime.Add(time.Hour), Fingerprint: "500-2", Title: "MyShow", Season: new(1), Episode: new(1), Type: library.Episode},
	}
	_, _, err = svc.ScanLibrary(context.Background(), "lib-tv")
	require.NoError(t, err)

	replaced, _ := replacedAndAdded(bus, settled)
	assert.Equal(t, 1, replaced, "new content under the same path and size is a replaced file")
	after := itemsByType(mediaRepo, "episode")
	require.Len(t, after, 1)
	assert.Equal(t, "500-2", after[0].File.Fingerprint)
}
