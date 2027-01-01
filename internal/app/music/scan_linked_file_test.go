package music_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmusic "github.com/eveyproject/evey/internal/app/music"
	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/music/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// A track recorded with the size and date of the link it is reached through
// is that same track when its content hash agrees: the scan corrects the two
// values, reads no tag again and announces nothing. Another file behind the
// link (another hash) is processed as a changed file.
func TestScanDirectory_TrackRecordedAsItsLink_IsNotProcessedAgain(t *testing.T) {
	const dir, path = "/fake/music", "/fake/music/album/song.mp3"
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	fileMod := linkMod.Add(-48 * time.Hour)
	ctx := context.Background()

	repo := fakes.NewFakeMusicTrackRepository()
	_, err := repo.Upsert(ctx, music.Track{
		ID: "t1", LibraryID: "lib-1", Title: "Kept", Artist: "A", Album: "B", FilePath: path,
		FileSize: 40, ModTime: linkMod, FileHash: "hash-1", MimeType: "audio/mpeg",
	})
	require.NoError(t, err)

	scanner := fakes.NewFakeMusicScanner()
	scanner.Files = []music.ScannedAudioFile{{Path: path, Size: 7_000_000, ModTime: fileMod, MimeType: "audio/mpeg", LinkSize: 40, LinkModTime: linkMod}}
	scanner.FileData[path] = []byte("ID3fake")
	scanner.Hashes[path] = "hash-1"
	bus := sharedfakes.NewFakeEventBus()
	svc := appmusic.NewService(repo, bus, nil, scanner)

	for pass := range 2 {
		count, scanErr := svc.ScanDirectory(ctx, "lib-1", dir)
		require.NoError(t, scanErr)
		assert.Zero(t, count, "pass %d: the track is processed again", pass)
		assert.Empty(t, bus.PublishedEvents(), "pass %d: the track is announced", pass)
	}
	got, err := repo.GetByID(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "Kept", got.Title)
	assert.Equal(t, int64(7_000_000), got.FileSize)
	assert.True(t, got.ModTime.Equal(fileMod))

	// Back to the link's description, with another file behind the link.
	require.NoError(t, repo.UpdateFileStat(ctx, "t1", 40, linkMod))
	scanner.Hashes[path] = "hash-2"
	_, err = svc.ScanDirectory(ctx, "lib-1", dir)
	require.NoError(t, err)
	got, err = repo.GetByID(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "hash-2", got.FileHash, "another file behind the link is not read")
	assert.Equal(t, int64(7_000_000), got.FileSize)
}
