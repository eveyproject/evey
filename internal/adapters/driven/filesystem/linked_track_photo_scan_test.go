package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/photo"
)

// A track reached through a symbolic link is reported with the size and date
// of the file, and with the link's own beside them. A link to a folder is left
// out; a link whose target is absent is reported as such, so its row is not
// taken for deleted.
func TestMusicScanner_LinkedFileCarriesItsTargetSizeAndDate(t *testing.T) {
	target := filepath.Join(t.TempDir(), "elsewhere.mp3")
	require.NoError(t, os.WriteFile(target, make([]byte, 4096), 0644))
	want, err := os.Stat(target)
	require.NoError(t, err)
	root := t.TempDir()
	link := filepath.Join(root, "linked.mp3")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "folder.mp3")))
	require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "broken.mp3")))
	own, err := os.Lstat(link)
	require.NoError(t, err)

	var found []music.ScannedAudioFile
	require.NoError(t, NewMusicScanner().WalkAudioFiles(context.Background(), root, func(f music.ScannedAudioFile) error {
		found = append(found, f)
		return nil
	}))
	require.Len(t, found, 2)
	assert.True(t, found[0].TargetMissing)
	assert.Equal(t, "broken", filepath.Base(found[0].Path)[:6])
	assert.Zero(t, found[0].Size)
	assert.Equal(t, link, found[1].Path)
	assert.False(t, found[1].TargetMissing)
	assert.Equal(t, int64(4096), found[1].Size)
	assert.True(t, want.ModTime().Equal(found[1].ModTime))
	assert.Equal(t, own.Size(), found[1].LinkSize)
	assert.True(t, own.ModTime().Equal(found[1].LinkModTime))
}

// A photo reached through a symbolic link is reported with the size and date
// of the file, and with the link's own beside them. A link to a folder is left
// out; a link whose target is absent is reported as such, so its row is not
// taken for deleted.
func TestPhotoScanner_LinkedFileCarriesItsTargetSizeAndDate(t *testing.T) {
	target := filepath.Join(t.TempDir(), "elsewhere.jpg")
	require.NoError(t, os.WriteFile(target, make([]byte, 4096), 0644))
	want, err := os.Stat(target)
	require.NoError(t, err)
	root := t.TempDir()
	link := filepath.Join(root, "linked.jpg")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "folder.jpg")))
	require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "broken.jpg")))
	own, err := os.Lstat(link)
	require.NoError(t, err)

	var found []photo.ScannedImageFile
	require.NoError(t, NewPhotoScanner().WalkImageFiles(context.Background(), root, func(f photo.ScannedImageFile) error {
		found = append(found, f)
		return nil
	}))
	require.Len(t, found, 2)
	assert.True(t, found[0].TargetMissing)
	assert.Equal(t, "broken", filepath.Base(found[0].Path)[:6])
	assert.Zero(t, found[0].Size)
	assert.Equal(t, link, found[1].Path)
	assert.False(t, found[1].TargetMissing)
	assert.Equal(t, int64(4096), found[1].Size)
	assert.True(t, want.ModTime().Equal(found[1].ModTime))
	assert.Equal(t, own.Size(), found[1].LinkSize)
	assert.True(t, own.ModTime().Equal(found[1].LinkModTime))
}
