// Package avatarfile is where profile pictures live on disk: under the data
// directory's avatars folder, named after the profile, the path relative to
// the data directory kept in profiles.avatar_path and served by the avatar
// route. The upload handler and the history import both store through it.
package avatarfile

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
)

// Dir is the pictures folder, relative to the data directory.
const Dir = "avatars"

// ErrNotImage refuses bytes that are not a picture by their content.
var ErrNotImage = errors.New("avatar: not an image")

// Ext is the file extension of a picture's sniffed content type; anything
// else that is an image is stored as .jpg, as the upload always did.
func Ext(contentType string) string {
	switch {
	case strings.Contains(contentType, "png"):
		return ".png"
	case strings.Contains(contentType, "webp"):
		return ".webp"
	case strings.Contains(contentType, "gif"):
		return ".gif"
	}
	return ".jpg"
}

// Store writes and removes pictures under a data directory.
type Store struct {
	DataDir string
}

// Save writes data as a new picture of the profile and returns its path
// relative to the data directory. The name is new on every call, so a
// caller whose transaction rolls back removes it and the current picture is
// untouched.
func (s Store) Save(profileID shared.ProfileID, data []byte) (string, error) {
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "image/") {
		return "", ErrNotImage
	}
	dir := filepath.Join(s.DataDir, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := filepath.Base(string(profileID)) + "-" + id.New("") + Ext(ct)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", err
	}
	return filepath.Join(Dir, name), nil
}

// Remove deletes a stored picture by its avatar_path. A path outside the
// pictures folder is refused, a missing file is not an error.
func (s Store) Remove(avatarPath string) {
	if avatarPath == "" {
		return
	}
	root, rootErr := filepath.Abs(filepath.Join(s.DataDir, Dir))
	full, fullErr := filepath.Abs(filepath.Join(s.DataDir, avatarPath))
	if rootErr != nil || fullErr != nil || !strings.HasPrefix(full, root+string(filepath.Separator)) {
		slog.Warn("avatar: refused to remove a path outside the pictures folder", slog.String("path", avatarPath))
		return
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		slog.Warn("avatar: remove", slog.String("path", avatarPath), slog.Any("err", err))
	}
}
