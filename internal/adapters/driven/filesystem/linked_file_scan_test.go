package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The film scan hands the link's own size and date beside the film's, and
// none for a plain file.
func TestScan_LinkedFileCarriesItsLinkSizeAndDate(t *testing.T) {
	target := filepath.Join(t.TempDir(), "elsewhere.mkv")
	require.NoError(t, os.WriteFile(target, make([]byte, 4096), 0644))
	root := t.TempDir()
	link := filepath.Join(root, "linked.mkv")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, os.WriteFile(filepath.Join(root, "plain.mkv"), make([]byte, 2048), 0644))
	own, err := os.Lstat(link)
	require.NoError(t, err)

	found, err := NewScanner().Scan(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, found, 2)
	for _, f := range found {
		if f.Path == link {
			assert.Equal(t, own.Size(), f.LinkSize)
			assert.True(t, own.ModTime().Equal(f.LinkModTime))
			continue
		}
		assert.Zero(t, f.LinkSize)
		assert.True(t, f.LinkModTime.IsZero())
	}
}
