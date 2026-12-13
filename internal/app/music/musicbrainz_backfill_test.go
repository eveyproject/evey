package music_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmusic "github.com/eveyproject/evey/internal/app/music"
	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/music/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// flacWithComments is a FLAC header holding only a Vorbis comment block: all a
// tag reader needs.
func flacWithComments(comments ...string) []byte {
	var body bytes.Buffer
	le := func(n int) { _ = binary.Write(&body, binary.LittleEndian, uint32(n)) }
	le(len("evey"))
	body.WriteString("evey")
	le(len(comments))
	for _, c := range comments {
		le(len(c))
		body.WriteString(c)
	}
	n := body.Len()
	out := []byte("fLaC")
	out = append(out, 0x80|4, byte(n>>16), byte(n>>8), byte(n))
	return append(out, body.Bytes()...)
}

const backfillRG = "f5093c06-23e3-404f-aeaa-40f72885ee3a"

// A file scanned before the MusicBrainz columns existed is not scanned again
// (it has not changed): its tags are read once for those ids, then never again.
func TestScanDirectory_ReadsMusicBrainzTagsOfTracksScannedBefore(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	old := time.Now().Add(-time.Hour)
	repo.SeedUnread(music.Track{ID: "t1", LibraryID: "lib-1", Title: "T", FilePath: "/lib/a/01.flac",
		FileSize: 100, FileHash: "h1", ModTime: old})
	repo.SeedUnread(music.Track{ID: "t2", LibraryID: "lib-1", Title: "U", FilePath: "/lib/a/02.flac",
		FileSize: 100, FileHash: "h2", ModTime: old})
	scanner.Files = []music.ScannedAudioFile{
		{Path: "/lib/a/01.flac", Size: 100, MimeType: "audio/flac", ModTime: old},
		{Path: "/lib/a/02.flac", Size: 100, MimeType: "audio/flac", ModTime: old},
	}
	scanner.Hashes["/lib/a/01.flac"], scanner.Hashes["/lib/a/02.flac"] = "h1", "h2"
	scanner.FileData["/lib/a/01.flac"] = flacWithComments("MUSICBRAINZ_RELEASEGROUPID="+backfillRG,
		"TRACKNUMBER=1", "TOTALTRACKS=2", "DISCNUMBER=1", "DISCTOTAL=1")
	scanner.FileData["/lib/a/02.flac"] = flacWithComments("TITLE=untagged")

	cs := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	_, err := cs.ScanDirectory(context.Background(), "lib-1", "/lib")
	require.NoError(t, err)

	t1, err := repo.GetByID(context.Background(), "t1")
	require.NoError(t, err)
	assert.Equal(t, backfillRG, t1.MBReleaseGroupID)
	assert.Equal(t, 2, t1.TrackTotal)
	assert.Equal(t, 1, t1.DiscTotal)
	left, err := repo.ListMusicBrainzUnread(context.Background(), "lib-1", "", 10)
	require.NoError(t, err)
	assert.Empty(t, left, "a file read without MusicBrainz tags is read all the same")
}

// A file the scan cannot open stays unread, for the next scan.
func TestScanDirectory_UnreadableFileStaysUnread(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	old := time.Now().Add(-time.Hour)
	repo.SeedUnread(music.Track{ID: "t1", LibraryID: "lib-1", Title: "T", FilePath: "/lib/a/01.flac",
		FileSize: 100, FileHash: "h1", ModTime: old})
	scanner.Files = []music.ScannedAudioFile{{Path: "/lib/a/01.flac", Size: 100, MimeType: "audio/flac", ModTime: old}}
	scanner.Hashes["/lib/a/01.flac"] = "h1"

	cs := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	_, err := cs.ScanDirectory(context.Background(), "lib-1", "/lib")
	require.NoError(t, err)

	left, err := repo.ListMusicBrainzUnread(context.Background(), "lib-1", "", 10)
	require.NoError(t, err)
	assert.Len(t, left, 1)
}

// A new file is read whole by the scan, MusicBrainz ids included.
func TestScanDirectory_NewFileStoresItsMusicBrainzIDs(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	scanner.Files = []music.ScannedAudioFile{{Path: "/lib/b/01.flac", Size: 100, MimeType: "audio/flac", ModTime: time.Now()}}
	scanner.Hashes["/lib/b/01.flac"] = "hb"
	scanner.FileData["/lib/b/01.flac"] = flacWithComments("TITLE=One", "MUSICBRAINZ_RELEASEGROUPID="+backfillRG,
		"TRACKNUMBER=1", "TRACKTOTAL=9")

	cs := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	_, err := cs.ScanDirectory(context.Background(), "lib-1", "/lib")
	require.NoError(t, err)

	all, err := repo.ListAllByLibrary(context.Background(), "lib-1")
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, backfillRG, all[0].MBReleaseGroupID)
	assert.Equal(t, 9, all[0].TrackTotal)
}
