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

// A track reached through a link whose target does not answer (an unmounted
// disk) stays as it is: seen, so not pruned, and neither read, nor updated,
// nor announced. It is found unchanged when the target is back, and pruned
// like any file once the link itself is removed.
func TestScanDirectory_LinkWhoseTargetIsAbsent_KeepsItsRowUntouched(t *testing.T) {
	const dir, linkedPath, plainPath = "/fake/lib", "/fake/lib/album/linked.mp3", "/fake/lib/album/plain.mp3"
	mod := time.Unix(1_700_000_000, 0).UTC()
	ctx := context.Background()

	repo := fakes.NewFakeMusicTrackRepository()
	_, upErrlinked := repo.Upsert(ctx, music.Track{ID: "linked", LibraryID: "lib-1", Title: "Kept", Artist: "A", Album: "B", FilePath: linkedPath, FileSize: 7_000_000, ModTime: mod, FileHash: "hash-linked", MimeType: "audio/mpeg"})
	require.NoError(t, upErrlinked)
	_, upErrplain := repo.Upsert(ctx, music.Track{ID: "plain", LibraryID: "lib-1", Title: "Kept", Artist: "A", Album: "B", FilePath: plainPath, FileSize: 6_000_000, ModTime: mod, FileHash: "hash-plain", MimeType: "audio/mpeg"})
	require.NoError(t, upErrplain)
	before, err := repo.GetByID(ctx, "linked")
	require.NoError(t, err)

	linked := music.ScannedAudioFile{Path: linkedPath, Size: 7_000_000, ModTime: mod, MimeType: "audio/mpeg"}
	plain := music.ScannedAudioFile{Path: plainPath, Size: 6_000_000, ModTime: mod, MimeType: "audio/mpeg"}
	scanner := fakes.NewFakeMusicScanner()
	scanner.ExistingPaths = map[string]bool{plainPath: true}
	bus := sharedfakes.NewFakeEventBus()
	svc := appmusic.NewService(repo, bus, nil, scanner)
	untouched := func(step string) {
		t.Helper()
		count, scanErr := svc.ScanDirectory(ctx, "lib-1", dir)
		require.NoError(t, scanErr)
		assert.Zero(t, count, "%s: a file is processed", step)
		got, getErr := repo.GetByID(ctx, "linked")
		require.NoError(t, getErr, "%s: the row is gone", step)
		assert.Equal(t, before, got, step)
		assert.Empty(t, bus.PublishedEvents(), "%s: something is announced", step)
	}

	// The disk behind the link is unmounted: the link is listed, its target is not.
	scanner.Files = []music.ScannedAudioFile{{Path: linkedPath, MimeType: "audio/mpeg", TargetMissing: true}, plain}
	untouched("target absent")

	// The disk is back.
	scanner.Files = []music.ScannedAudioFile{linked, plain}
	untouched("target back")

	// The link itself is removed.
	scanner.Files = []music.ScannedAudioFile{plain}
	_, err = svc.ScanDirectory(ctx, "lib-1", dir)
	require.NoError(t, err)
	_, err = repo.GetByID(ctx, "linked")
	require.Error(t, err, "a row whose link is removed stays in the library")
	_, err = repo.GetByID(ctx, "plain")
	require.NoError(t, err)
}
