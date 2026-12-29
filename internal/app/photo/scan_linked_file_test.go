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

// A photo recorded with the size and date of the link it is reached through
// is that same photo when its content hash agrees: the scan corrects the two
// values, reads the picture no further and announces nothing. Another file
// behind the link (another hash) is processed as a changed file.
func TestScanDirectory_PhotoRecordedAsItsLink_IsNotProcessedAgain(t *testing.T) {
	const dir, path = "/fake/photos", "/fake/photos/Voyage/pic.jpg"
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	fileMod := linkMod.Add(-48 * time.Hour)
	ctx := context.Background()

	repo := photofakes.NewFakeRepository()
	require.NoError(t, repo.Upsert(ctx, photo.Photo{
		ID: "p1", LibraryID: "lib1", Title: "Kept", Album: "Voyage", FilePath: path,
		FileSize: 40, ModTime: linkMod, FileHash: "hash-1", MimeType: "image/jpeg",
	}))

	scanner := photofakes.NewFakePhotoScanner()
	scanner.Files = []photo.ScannedImageFile{{Path: path, Size: 3_000_000, ModTime: fileMod, MimeType: "image/jpeg", LinkSize: 40, LinkModTime: linkMod}}
	scanner.FileData[path] = []byte{0xFF, 0xD8, 0xFF, 0xD9}
	scanner.Hashes[path] = "hash-1"
	bus := sharedfakes.NewFakeEventBus()
	svc := appphoto.NewService(repo, bus, nil, scanner)

	for pass := range 2 {
		count, err := svc.ScanDirectory(ctx, "lib1", dir)
		require.NoError(t, err)
		assert.Zero(t, count, "pass %d: the photo is processed again", pass)
		assert.Empty(t, bus.PublishedEvents(), "pass %d: the photo is announced", pass)
	}
	got, err := repo.GetByID(ctx, "p1")
	require.NoError(t, err)
	assert.Equal(t, "Kept", got.Title)
	assert.Equal(t, int64(3_000_000), got.FileSize)
	assert.True(t, got.ModTime.Equal(fileMod))

	// Back to the link's description, with another file behind the link.
	require.NoError(t, repo.UpdateFileStat(ctx, "p1", 40, linkMod))
	scanner.Hashes[path] = "hash-2"
	_, err = svc.ScanDirectory(ctx, "lib1", dir)
	require.NoError(t, err)
	// The fake keys its rows by id where the database keys them by path: the
	// processed file is the row that carries the new hash.
	all, err := repo.ListAllByLibrary(ctx, "lib1")
	require.NoError(t, err)
	var processed *photo.Photo
	for i := range all {
		if all[i].FilePath == path && all[i].FileHash == "hash-2" {
			processed = &all[i]
		}
	}
	require.NotNil(t, processed, "another file behind the link is not read")
	assert.Equal(t, int64(3_000_000), processed.FileSize)
}
