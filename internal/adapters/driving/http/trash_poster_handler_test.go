package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	applibrary "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTrashPosters struct {
	local, url string
	err        error
	asked      []string
}

func (s *stubTrashPosters) TrashedPoster(_ context.Context, p string) (string, string, error) {
	s.asked = append(s.asked, p)
	return s.local, s.url, s.err
}

// stubResizer writes a marker where the resized image is asked for.
type stubResizer struct{ widths []int }

func (s *stubResizer) ConvertToWebP(context.Context, string, string, int) error { return nil }
func (s *stubResizer) ResizeAndConvertToWebP(_ context.Context, _, dst string, width, _ int) error {
	s.widths = append(s.widths, width)
	return os.WriteFile(dst, []byte("webp"), 0o644)
}

func getTrashPoster(h http.HandlerFunc, query string, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/media/trash/poster?"+query, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestTrashPoster_NotFoundWithoutAPosterOrOutsideATrash(t *testing.T) {
	for name, err := range map[string]error{
		"no record or no poster": shared.ErrNotFound,
		"outside a trash":        applibrary.ErrPurgeNotInTrash,
	} {
		src := &stubTrashPosters{err: err}
		rec := getTrashPoster(trashPosterHandler(src, nil), "trashed_path="+url.QueryEscape("/etc/passwd"), "")
		assert.Equal(t, http.StatusNotFound, rec.Code, name)
		assert.NotContains(t, rec.Body.String(), "root:", name)
		assert.Equal(t, []string{"/etc/passwd"}, src.asked)
	}
	rec := getTrashPoster(trashPosterHandler(&stubTrashPosters{}, nil), "", "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = getTrashPoster(trashPosterHandler(&stubTrashPosters{err: errors.New("database is gone")}, nil), "trashed_path=/x", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "database")
}

func TestTrashPoster_ServesTheCopyResizedAsWebPForABrowserThatTakesIt(t *testing.T) {
	poster := filepath.Join(t.TempDir(), "abc.jpg")
	require.NoError(t, os.WriteFile(poster, []byte("jpeg bytes"), 0o644))
	resizer := &stubResizer{}
	h := trashPosterHandler(&stubTrashPosters{local: poster, url: "https://images.example/p.jpg"}, resizer)

	plain := getTrashPoster(h, "trashed_path=/lib/.evey-trash/a.mkv&w=342", "")
	assert.Equal(t, http.StatusOK, plain.Code)
	assert.Equal(t, "jpeg bytes", plain.Body.String())
	assert.Equal(t, "private, max-age=3600", plain.Header().Get("Cache-Control"))
	assert.Equal(t, "Accept", plain.Header().Get("Vary"))
	assert.Empty(t, resizer.widths)

	webp := getTrashPoster(h, "trashed_path=/lib/.evey-trash/a.mkv&w=340", "image/avif,image/webp,*/*")
	assert.Equal(t, http.StatusOK, webp.Code)
	assert.Equal(t, "webp", webp.Body.String())
	assert.Equal(t, "image/webp", webp.Header().Get("Content-Type"))
	assert.Equal(t, []int{342}, resizer.widths, "snapped to a width the server keeps")

	getTrashPoster(h, "trashed_path=/lib/.evey-trash/a.mkv&w=342", "image/webp")
	assert.Len(t, resizer.widths, 1, "the resized copy is made once")
}

func TestTrashPoster_RedirectsToTheProviderWhenNoCopyIsHeld(t *testing.T) {
	h := trashPosterHandler(&stubTrashPosters{url: "https://image.tmdb.org/t/p/original/p.jpg"}, nil)
	rec := getTrashPoster(h, "trashed_path=/lib/.evey-trash/a.mkv", "")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "https://image.tmdb.org/t/p/original/p.jpg", rec.Header().Get("Location"))

	bad := getTrashPoster(trashPosterHandler(&stubTrashPosters{url: "javascript:alert(1)"}, nil), "trashed_path=/lib/.evey-trash/a.mkv", "")
	assert.Equal(t, http.StatusNotFound, bad.Code)
}
