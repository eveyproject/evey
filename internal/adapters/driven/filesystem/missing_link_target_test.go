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

// listing is what one scan says of a path: listed or not, and with its
// target missing or not.
type listing struct{ listed, targetMissing bool }

// A file reached through a symbolic link, over the life of its target: there,
// absent (an unmounted disk), back, then the link itself removed. While the
// link stands the path is listed and counts as on disk, target or not; once
// the link is removed it is neither.
func TestScanners_LinkWhoseTargetComesAndGoes(t *testing.T) {
	scans := map[string]struct {
		ext    string
		list   func(t *testing.T, root, path string) listing
		exists func(path string) bool
	}{
		"film": {".mkv", func(t *testing.T, root, path string) listing {
			found, err := NewScanner().Scan(context.Background(), root)
			require.NoError(t, err)
			for _, f := range found {
				if f.Path == path {
					return listing{true, f.TargetMissing}
				}
			}
			return listing{}
		}, NewScanner().FileExists},
		"track": {".mp3", func(t *testing.T, root, path string) listing {
			var got listing
			require.NoError(t, NewMusicScanner().WalkAudioFiles(context.Background(), root, func(f music.ScannedAudioFile) error {
				if f.Path == path {
					got = listing{true, f.TargetMissing}
				}
				return nil
			}))
			return got
		}, NewMusicScanner().Exists},
		"photo": {".jpg", func(t *testing.T, root, path string) listing {
			var got listing
			require.NoError(t, NewPhotoScanner().WalkImageFiles(context.Background(), root, func(f photo.ScannedImageFile) error {
				if f.Path == path {
					got = listing{true, f.TargetMissing}
				}
				return nil
			}))
			return got
		}, NewPhotoScanner().Exists},
	}
	for name, s := range scans {
		t.Run(name, func(t *testing.T) {
			disk := t.TempDir()
			target := filepath.Join(disk, "file"+s.ext)
			away := filepath.Join(disk, "unmounted"+s.ext)
			require.NoError(t, os.WriteFile(target, make([]byte, 4096), 0644))
			root := t.TempDir()
			link := filepath.Join(root, "linked"+s.ext)
			require.NoError(t, os.Symlink(target, link))

			assert.Equal(t, listing{true, false}, s.list(t, root, link))
			assert.True(t, s.exists(link))

			require.NoError(t, os.Rename(target, away))
			assert.Equal(t, listing{true, true}, s.list(t, root, link), "a link whose target is absent is not listed as such")
			assert.True(t, s.exists(link), "a link whose target is absent reads as a deleted file")

			require.NoError(t, os.Rename(away, target))
			assert.Equal(t, listing{true, false}, s.list(t, root, link))

			require.NoError(t, os.Remove(link))
			assert.Equal(t, listing{}, s.list(t, root, link))
			assert.False(t, s.exists(link), "a removed link still reads as on disk")
		})
	}
}
