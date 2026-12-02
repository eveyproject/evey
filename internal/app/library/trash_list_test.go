package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, p string, n int) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, make([]byte, n), 0o644))
}

func trashLibs(root string) []*library.Library {
	return []*library.Library{{ID: "lib-1", Name: "Films", Paths: []string{root}}}
}

func TestListTrash_FoldsCompanionsAndSkipsPartialsAndLinks(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	write(t, filepath.Join(trash, "Dune (2021)", "Dune.mkv"), 1000)
	write(t, filepath.Join(trash, "Dune (2021)", "Dune.fr.srt"), 30)
	write(t, filepath.Join(trash, "Dune (2021)", "Dune.nfo"), 20)
	write(t, filepath.Join(trash, "Dune (2021)", "Dune.2021.mkv"), 400)
	write(t, filepath.Join(trash, "Alien.mkv"+partialSuffix), 999)
	write(t, filepath.Join(trash, "orphan.srt"), 5)
	write(t, filepath.Join(root, "Kept (2020)", "Kept.mkv"), 77)
	require.NoError(t, os.Symlink(filepath.Join(root, "Kept (2020)", "Kept.mkv"), filepath.Join(trash, "link.mkv")))

	got := listTrash(context.Background(), trashLibs(root))

	require.Len(t, got, 3)
	assert.Equal(t, filepath.Join(trash, "Dune (2021)", "Dune.mkv"), got[0].Path)
	assert.Equal(t, filepath.Join(root, "Dune (2021)", "Dune.mkv"), got[0].OriginalPath)
	assert.Equal(t, int64(1000), got[0].Size)
	assert.Equal(t, 2, got[0].Companions)
	assert.Equal(t, int64(50), got[0].CompanionSize)
	assert.Equal(t, "lib-1", got[0].LibraryID)
	assert.Equal(t, "Films", got[0].LibraryName)
	assert.WithinDuration(t, time.Now(), got[0].TrashedAt, time.Minute)
	assert.Equal(t, filepath.Join(trash, "Dune (2021)", "Dune.2021.mkv"), got[1].Path)
	assert.Equal(t, 0, got[1].Companions)
	assert.Equal(t, filepath.Join(trash, "orphan.srt"), got[2].Path)
}

func TestListTrash_NoTrashFolderIsEmpty(t *testing.T) {
	assert.Empty(t, listTrash(context.Background(), trashLibs(t.TempDir())))
}

func TestPurgeOne_DeletesFileCompanionsAndEmptiedFolders(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	film := filepath.Join(trash, "Saga", "Dune (2021)", "Dune.mkv")
	write(t, film, 1000)
	write(t, filepath.Join(trash, "Saga", "Dune (2021)", "Dune.fr.srt"), 30)
	other := filepath.Join(trash, "Saga", "Other.mkv")
	write(t, other, 10)

	freed, err := purgeOne(trashLibs(root), film)

	require.NoError(t, err)
	assert.Equal(t, int64(1030), freed)
	assert.False(t, exists(filepath.Join(trash, "Saga", "Dune (2021)")), "the emptied folder goes")
	assert.True(t, exists(other), "a neighbour stays")

	_, err = purgeOne(trashLibs(root), other)
	require.NoError(t, err)
	assert.False(t, exists(filepath.Join(trash, "Saga")))
	assert.True(t, exists(trash), "the trash folder itself stays")
}

func TestPurgeOne_KeepsAnotherCopySharingTheName(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	write(t, filepath.Join(trash, "Dune.mkv"), 10)
	write(t, filepath.Join(trash, "Dune.2021.mkv"), 10)

	_, err := purgeOne(trashLibs(root), filepath.Join(trash, "Dune.mkv"))

	require.NoError(t, err)
	assert.True(t, exists(filepath.Join(trash, "Dune.2021.mkv")))
}

func TestPurgeOne_Refusals(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	live := filepath.Join(root, "Kept (2020)", "Kept.mkv")
	write(t, live, 77)
	write(t, filepath.Join(trash, "dir", "a.mkv"), 1)
	write(t, filepath.Join(trash, "b.mkv"+partialSuffix), 1)
	link := filepath.Join(trash, "link.mkv")
	require.NoError(t, os.Symlink(live, link))
	outside := filepath.Join(t.TempDir(), TrashDirName, "x.mkv")
	write(t, outside, 1)

	for name, p := range map[string]string{
		"a live library file":         live,
		"the trash folder":            trash,
		"a folder of the trash":       filepath.Join(trash, "dir"),
		"a path climbing out":         filepath.Join(trash, "..", "Kept (2020)", "Kept.mkv"),
		"an unclean path":             trash + "/dir/../../Kept (2020)/Kept.mkv",
		"a relative path":             "b.mkv",
		"a copy still being written":  filepath.Join(trash, "b.mkv"+partialSuffix),
		"a link":                      link,
		"a trash outside any library": outside,
	} {
		_, err := purgeOne(trashLibs(root), p)
		require.ErrorIs(t, err, ErrPurgeNotInTrash, name)
	}
	assert.True(t, exists(live))
	assert.True(t, exists(outside))
	_, err := os.Lstat(link)
	require.NoError(t, err, "the link is not removed")

	_, err = purgeOne(trashLibs(root), filepath.Join(trash, "gone.mkv"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// A link to a folder, anywhere on the way to the file, must never lead a
// deletion out of the trash.
func TestPurgeOne_NeverFollowsALinkedFolder(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	write(t, filepath.Join(trash, "keep.mkv"), 1)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.mkv")
	write(t, victim, 10)
	write(t, filepath.Join(outside, "victim.fr.srt"), 10)
	require.NoError(t, os.Symlink(outside, filepath.Join(trash, "link")))
	live := filepath.Join(root, "Kept (2020)", "Kept.mkv")
	write(t, live, 77)
	require.NoError(t, os.Symlink(filepath.Join(root, "Kept (2020)"), filepath.Join(trash, "Kept (2020)")))

	_, err := purgeOne(trashLibs(root), filepath.Join(trash, "link", "victim.mkv"))
	require.Error(t, err)
	_, err = purgeOne(trashLibs(root), filepath.Join(trash, "Kept (2020)", "Kept.mkv"))
	require.Error(t, err)

	assert.True(t, exists(victim), "a file outside the library")
	assert.True(t, exists(filepath.Join(outside, "victim.fr.srt")))
	assert.True(t, exists(live), "a live file of the library")
}

func TestPurgeOne_TrashFolderThatIsALinkIsRefused(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.mkv")
	write(t, victim, 10)
	require.NoError(t, os.Symlink(outside, filepath.Join(root, TrashDirName)))

	assert.Empty(t, listTrash(context.Background(), trashLibs(root)))
	_, err := purgeOne(trashLibs(root), filepath.Join(root, TrashDirName, "victim.mkv"))

	require.ErrorIs(t, err, ErrPurgeNotInTrash)
	assert.True(t, exists(victim))
}

// "Dune.Part.Two.srt" belongs to "Dune.Part.Two.mkv", not to "Dune.mkv".
func TestCompanions_GoWithTheLongestVideoName(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, TrashDirName)
	write(t, filepath.Join(trash, "dune.mkv"), 100)
	write(t, filepath.Join(trash, "dune.fr.srt"), 3)
	write(t, filepath.Join(trash, "dune.part.two.mkv"), 200)
	write(t, filepath.Join(trash, "dune.part.two.srt"), 7)

	got := listTrash(context.Background(), trashLibs(root))
	require.Len(t, got, 2)
	assert.Equal(t, "dune.part.two.mkv", filepath.Base(got[0].Path))
	assert.Equal(t, 1, got[0].Companions)
	assert.Equal(t, 1, got[1].Companions)

	freed, err := purgeOne(trashLibs(root), filepath.Join(trash, "dune.mkv"))
	require.NoError(t, err)
	assert.Equal(t, int64(103), freed)
	assert.True(t, exists(filepath.Join(trash, "dune.part.two.srt")))

	// The same rule on the way into the trash.
	write(t, filepath.Join(root, "f", "dune.mkv"), 1)
	write(t, filepath.Join(root, "f", "dune.part.two.mkv"), 1)
	write(t, filepath.Join(root, "f", "dune.part.two.srt"), 1)
	_, err = moveToTrash(root, filepath.Join(root, "f", "dune.mkv"))
	require.NoError(t, err)
	assert.True(t, exists(filepath.Join(root, "f", "dune.part.two.srt")))
}

func TestPurgeOne_AFileNameStartingWithDotsIsAFile(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, TrashDirName, "..And Justice for All.mkv")
	write(t, p, 4)

	_, err := purgeOne(trashLibs(root), p)

	require.NoError(t, err)
	assert.False(t, exists(p))
}

// A purge may remove the folder a move to the trash has just made.
func TestTrashMediaItem_SurvivesItsFolderBeingPurgedMeanwhile(t *testing.T) {
	root := t.TempDir()
	svc, _, _, video := newTrashSvc(t, root)
	real := rename
	rename = func(from, to string) error {
		rename = real
		require.NoError(t, os.Remove(filepath.Dir(to)))
		return real(from, to)
	}
	t.Cleanup(func() { rename = real })

	res, err := svc.TrashMediaItem(context.Background(), "m1")

	require.NoError(t, err)
	assert.False(t, exists(video))
	assert.True(t, exists(res.TrashedPath))
}

func TestPurgeTrash_AllEmptiesEveryTrashAndSparesTheLibrary(t *testing.T) {
	root := t.TempDir()
	svc, _, _, video := newTrashSvc(t, root)
	trash := filepath.Join(root, TrashDirName)
	write(t, filepath.Join(trash, "a", "A.mkv"), 10)
	write(t, filepath.Join(trash, "a", "A.nfo"), 2)
	write(t, filepath.Join(trash, "B.mkv"), 5)
	write(t, filepath.Join(trash, "C.mkv"+partialSuffix), 9)

	res, err := svc.PurgeTrash(context.Background(), []string{"/ignored"}, true)

	require.NoError(t, err)
	assert.Len(t, res.Purged, 2)
	assert.Equal(t, int64(17), res.FreedBytes)
	assert.Empty(t, res.Failed)
	assert.True(t, exists(video))
	assert.True(t, exists(filepath.Join(trash, "C.mkv"+partialSuffix)), "a copy in progress is left alone")
	assert.False(t, exists(filepath.Join(trash, "a")))
}

func TestPurgeTrash_ReportsEachRefusalAndGoesOn(t *testing.T) {
	root := t.TempDir()
	svc, _, _, video := newTrashSvc(t, root)
	ok := filepath.Join(root, TrashDirName, "B.mkv")
	write(t, ok, 5)

	res, err := svc.PurgeTrash(context.Background(), []string{video, ok}, false)

	require.NoError(t, err)
	assert.Equal(t, []string{ok}, res.Purged)
	require.Len(t, res.Failed, 1)
	assert.Equal(t, video, res.Failed[0].Path)
	require.ErrorIs(t, res.Failed[0].Err, ErrPurgeNotInTrash)
	assert.True(t, exists(video))
}
