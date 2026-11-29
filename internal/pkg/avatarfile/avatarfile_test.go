package avatarfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var png = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 32)...)

func TestStore_SaveIsANewFileAndRemoveStaysInTheFolder(t *testing.T) {
	dir := t.TempDir()
	s := Store{DataDir: dir}
	a, err := s.Save("prof-1", png)
	require.NoError(t, err)
	b, err := s.Save("prof-1", png)
	require.NoError(t, err)
	assert.NotEqual(t, a, b, "a new name on every save")
	assert.True(t, strings.HasPrefix(a, Dir+string(filepath.Separator)+"prof-1-"))
	assert.Equal(t, ".png", filepath.Ext(a))
	got, err := os.ReadFile(filepath.Join(dir, a))
	require.NoError(t, err)
	assert.Equal(t, png, got)

	_, err = s.Save("prof-1", []byte("<html></html>"))
	require.ErrorIs(t, err, ErrNotImage)

	outside := filepath.Join(dir, "keep.txt")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o644))
	s.Remove("keep.txt")
	s.Remove("avatars/../keep.txt")
	_, err = os.Stat(outside)
	require.NoError(t, err, "a path outside the pictures folder is never removed")
	s.Remove(a)
	_, err = os.Stat(filepath.Join(dir, a))
	assert.True(t, os.IsNotExist(err))
	s.Remove(a)
}

func TestExt(t *testing.T) {
	assert.Equal(t, ".png", Ext("image/png"))
	assert.Equal(t, ".webp", Ext("image/webp"))
	assert.Equal(t, ".gif", Ext("image/gif"))
	assert.Equal(t, ".jpg", Ext("image/jpeg"))
}
