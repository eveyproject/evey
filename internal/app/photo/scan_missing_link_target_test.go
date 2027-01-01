package photo_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appphoto "github.com/eveyproject/evey/internal/app/photo"
	"github.com/eveyproject/evey/internal/domain/photo"
	photofakes "github.com/eveyproject/evey/internal/domain/photo/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// A photo reached through a link whose target does not answer (an unmounted
// disk) stays as it is: seen, so not pruned, and neither read, nor updated,
// nor announced. It is found unchanged when the target is back, and pruned
// like any file once the link itself is removed.
func TestScanDirectory_LinkWhoseTargetIsAbsent_KeepsItsRowUntouched(t *testing.T) {
	const dir, linkedPath, plainPath = "/fake/lib", "/fake/lib/album/linked.jpg", "/fake/lib/album/plain.jpg"
	mod := time.Unix(1_700_000_000, 0).UTC()
	ctx := context.Background()

	repo := photofakes.NewFakeRepository()
	require.NoError(t, repo.Upsert(ctx, photo.Photo{ID: "linked", LibraryID: "lib1", Title: "Kept", Album: "album", FilePath: linkedPath, FileSize: 7_000_000, ModTime: mod, FileHash: "hash-linked", MimeType: "image/jpeg"}))
	require.NoError(t, repo.Upsert(ctx, photo.Photo{ID: "plain", LibraryID: "lib1", Title: "Kept", Album: "album", FilePath: plainPath, FileSize: 6_000_000, ModTime: mod, FileHash: "hash-plain", MimeType: "image/jpeg"}))
	before, err := repo.GetByID(ctx, "linked")
	require.NoError(t, err)

	linked := photo.ScannedImageFile{Path: linkedPath, Size: 7_000_000, ModTime: mod, MimeType: "image/jpeg"}
	plain := photo.ScannedImageFile{Path: plainPath, Size: 6_000_000, ModTime: mod, MimeType: "image/jpeg"}
	scanner := photofakes.NewFakePhotoScanner()
	scanner.ExistingPaths = map[string]bool{plainPath: true}
	bus := sharedfakes.NewFakeEventBus()
	svc := appphoto.NewService(repo, bus, nil, scanner)
	untouched := func(step string) {
		t.Helper()
		count, scanErr := svc.ScanDirectory(ctx, "lib1", dir)
		require.NoError(t, scanErr)
		assert.Zero(t, count, "%s: a file is processed", step)
		got, getErr := repo.GetByID(ctx, "linked")
		require.NoError(t, getErr, "%s: the row is gone", step)
		assert.Equal(t, before, got, step)
		assert.Empty(t, bus.PublishedEvents(), "%s: something is announced", step)
	}

	// The disk behind the link is unmounted: the link is listed, its target is not.
	scanner.Files = []photo.ScannedImageFile{{Path: linkedPath, MimeType: "image/jpeg", TargetMissing: true}, plain}
	untouched("target absent")

	// The disk is back.
	scanner.Files = []photo.ScannedImageFile{linked, plain}
	untouched("target back")

	// The link itself is removed.
	scanner.Files = []photo.ScannedImageFile{plain}
	_, err = svc.ScanDirectory(ctx, "lib1", dir)
	require.NoError(t, err)
	_, err = repo.GetByID(ctx, "linked")
	require.Error(t, err, "a row whose link is removed stays in the library")
	_, err = repo.GetByID(ctx, "plain")
	require.NoError(t, err)
}
