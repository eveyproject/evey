package library

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func touch(t *testing.T, p string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestLibraryRootOf_LongestRootAndNoEscape(t *testing.T) {
	roots := []string{"/media", "/media/films", "/"}
	assert.Equal(t, "/media/films", libraryRootOf(roots, "/media/films/Dune/Dune.mkv"))
	assert.Equal(t, "/media", libraryRootOf(roots, "/media/other/x.mkv"))
	// "/" is never a usable root, and a sibling with the same prefix is not inside.
	assert.Empty(t, libraryRootOf([]string{"/"}, "/x.mkv"))
	assert.Empty(t, libraryRootOf([]string{"/media"}, "/media2/x.mkv"))
}

// The video and its subtitles go to <root>/.evey-trash/<same path>; another
// copy of the same film in the same folder stays where it is.
func TestMoveToTrash_MovesVideoAndCompanionsOnly(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Dune")
	video := filepath.Join(dir, "Dune.mkv")
	touch(t, video)
	touch(t, filepath.Join(dir, "Dune.fr.srt"))
	touch(t, filepath.Join(dir, "Dune.nfo"))
	touch(t, filepath.Join(dir, "Dune.2021.mkv")) // another copy: must stay

	dest, err := moveToTrash(root, video)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(root, TrashDirName, "Dune", "Dune.mkv"), dest)
	assert.True(t, exists(dest))
	assert.False(t, exists(video))
	assert.True(t, exists(filepath.Join(root, TrashDirName, "Dune", "Dune.fr.srt")))
	assert.True(t, exists(filepath.Join(root, TrashDirName, "Dune", "Dune.nfo")))
	assert.True(t, exists(filepath.Join(dir, "Dune.2021.mkv")), "a sibling copy is not a companion")
}

// The same name trashed twice keeps both: the second gets a timestamp.
func TestMoveToTrash_NeverOverwrites(t *testing.T) {
	root := t.TempDir()
	video := filepath.Join(root, "Film.mkv")
	touch(t, filepath.Join(root, TrashDirName, "Film.mkv"))
	touch(t, video)

	dest, err := moveToTrash(root, video)
	require.NoError(t, err)
	assert.NotEqual(t, filepath.Join(root, TrashDirName, "Film.mkv"), dest)
	assert.True(t, exists(dest))
	assert.True(t, exists(filepath.Join(root, TrashDirName, "Film.mkv")))
}

// A file already gone is an error, and nothing is created in its place.
func TestMoveToTrash_MissingFileFails(t *testing.T) {
	root := t.TempDir()
	_, err := moveToTrash(root, filepath.Join(root, "gone.mkv"))
	require.Error(t, err)
	assert.True(t, IsTrashError(err))
}

// Trash then restore puts the video and its subtitles back where they were.
func TestRestoreTarget_RoundTrip(t *testing.T) {
	root := t.TempDir()
	video := filepath.Join(root, "Dune", "Dune.mkv")
	touch(t, video)
	touch(t, filepath.Join(root, "Dune", "Dune.fr.srt"))
	trashed, err := moveToTrash(root, video)
	require.NoError(t, err)

	libs := []*library.Library{{ID: "lib1", Paths: []string{root}}}
	dest, libID, err := restoreTarget(libs, trashed)
	require.NoError(t, err)
	assert.Equal(t, video, dest)
	assert.Equal(t, "lib1", libID)

	require.NoError(t, os.Rename(trashed, dest))
	moveCompanions(trashed, filepath.Dir(dest))
	assert.True(t, exists(video))
	assert.True(t, exists(filepath.Join(root, "Dune", "Dune.fr.srt")))
}

// Restore only ever moves a file OUT of a library trash, never anything else,
// and never over a file that took its place.
func TestRestoreTarget_Refusals(t *testing.T) {
	root := t.TempDir()
	libs := []*library.Library{{ID: "lib1", Paths: []string{root}}}
	for _, p := range []string{
		filepath.Join(root, "Dune.mkv"),                          // not in the trash
		"/etc/passwd",                                            // outside every library
		filepath.Join(root, TrashDirName),                        // the trash itself
		filepath.Join(root, TrashDirName, "..", "x.mkv"),         // not clean
		"relative/.evey-trash/x.mkv",                             // not absolute
		filepath.Join(root, TrashDirName, "x.mkv"+partialSuffix), // a copy still being written
	} {
		_, _, err := restoreTarget(libs, p)
		require.ErrorIs(t, err, ErrRestoreNotInTrash, p)
	}
	touch(t, filepath.Join(root, "Taken.mkv"))
	_, _, err := restoreTarget(libs, filepath.Join(root, TrashDirName, "Taken.mkv"))
	require.ErrorIs(t, err, ErrRestoreTaken)
}

// crossDevice makes every rename between two different folders fail like a
// move between disks (a mergerfs pool, two mounts), as rename(2) does; a
// rename inside one folder works.
func crossDevice(t *testing.T) {
	t.Helper()
	prev := rename
	rename = func(from, to string) error {
		if filepath.Dir(from) != filepath.Dir(to) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = prev })
}

// Across disks the trash still works, as mv does: the file and its subtitles
// are copied into .evey-trash, the originals removed, nothing partial left.
func TestMoveToTrash_AcrossDisks_CopiesThenRemoves(t *testing.T) {
	crossDevice(t)
	root := t.TempDir()
	video := filepath.Join(root, "films", "Dune.mkv")
	require.NoError(t, os.MkdirAll(filepath.Dir(video), 0o755))
	require.NoError(t, os.WriteFile(video, []byte("the whole film"), 0o640))
	touch(t, filepath.Join(root, "films", "Dune.fr.srt"))

	dest, err := moveToTrash(root, video)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(root, TrashDirName, "films", "Dune.mkv"), dest)
	got, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, "the whole film", string(got))
	assert.False(t, exists(video), "the original is removed once the copy is whole")
	assert.True(t, exists(filepath.Join(root, TrashDirName, "films", "Dune.fr.srt")))
	assert.False(t, exists(filepath.Join(root, "films", "Dune.fr.srt")))
	entries, err := os.ReadDir(filepath.Join(root, TrashDirName, "films"))
	require.NoError(t, err)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), partialSuffix, "no partial copy left behind")
	}
}

// A copy that cannot finish leaves the original where it was, and no partial
// file in the trash.
func TestMoveToTrash_AcrossDisks_FailedCopyKeepsOriginal(t *testing.T) {
	crossDevice(t)
	root := t.TempDir()
	video := filepath.Join(root, "films", "Dune.mkv")
	touch(t, video)
	trashDir := filepath.Join(root, TrashDirName, "films")
	require.NoError(t, os.MkdirAll(trashDir, 0o755))
	require.NoError(t, os.Chmod(trashDir, 0o555)) // the copy cannot be written
	t.Cleanup(func() { _ = os.Chmod(trashDir, 0o755) })
	if os.Getuid() == 0 {
		t.Skip("root writes through a read-only folder")
	}

	_, err := moveToTrash(root, video)
	require.Error(t, err)
	assert.True(t, exists(video), "the original stays when the copy fails")
}

// A copy never follows a link: a symlink planted in a library, pointing at a
// server secret, must not have that secret copied into the trash.
func TestMoveToTrash_AcrossDisks_RefusesSymlink(t *testing.T) {
	crossDevice(t)
	root := t.TempDir()
	secret := filepath.Join(t.TempDir(), "secret.key")
	require.NoError(t, os.WriteFile(secret, []byte("private"), 0o600))
	link := filepath.Join(root, "films", "Dune.mkv")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(secret, link))

	_, err := moveToTrash(root, link)
	require.Error(t, err)
	copied, _ := os.ReadFile(filepath.Join(root, TrashDirName, "films", "Dune.mkv"))
	assert.NotContains(t, string(copied), "private", "the secret must not reach the library")
	assert.True(t, exists(secret))
}
