package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"

	applibrary "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/urlvalidator"
)

// TrashPosterSource finds the poster the server kept for a trashed file.
type TrashPosterSource interface {
	TrashedPoster(ctx context.Context, trashedPath string) (localPath, sourceURL string, err error)
}

// trashPosterCache lets an administrator's browser keep a trash poster for
// an hour, and no shared cache at all. Not immutable as a media poster is:
// the same path can be trashed again, with another poster.
const trashPosterCache = "private, max-age=3600"

// trashPosterHandler serves the poster kept for a trashed file, named by
// ?trashed_path=. It serves the copy the server made when it moved the file
// (as WebP, resized to ?w=, for a browser that takes it), else redirects to
// the provider's address. It never opens the trashed file: the path is only
// looked up among the records, and only a path inside a library trash is.
// 404 when the file has no record or no poster.
func trashPosterHandler(src TrashPosterSource, conv ImageConverter) http.HandlerFunc {
	resizer := &mediaServe{imgConverter: conv}
	return func(w http.ResponseWriter, r *http.Request) {
		trashedPath := r.URL.Query().Get("trashed_path")
		if trashedPath == "" {
			http.Error(w, `{"message":"trashed_path is required"}`, http.StatusBadRequest)
			return
		}
		local, sourceURL, err := src.TrashedPoster(r.Context(), trashedPath)
		switch {
		case errors.Is(err, shared.ErrNotFound), errors.Is(err, applibrary.ErrPurgeNotInTrash):
			http.NotFound(w, r)
			return
		case err != nil:
			slog.ErrorContext(r.Context(), "trash poster", slog.Any("err", err))
			http.Error(w, `{"message":"internal error"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", trashPosterCache)
		if local != "" {
			width := parseRequestedWidth(r)
			if conv != nil && width > 0 && strings.Contains(r.Header.Get("Accept"), "image/webp") {
				variant := buildVariantPath(local, width)
				if fi, statErr := os.Stat(variant); statErr != nil || fi.Size() == 0 {
					if resErr := resizer.ensureArtworkVariant(r.Context(), local, variant, width); resErr != nil {
						slog.WarnContext(r.Context(), "trash poster resize", slog.Int("width", width), slog.Any("err", resErr))
						removeVariant(variant)
					}
				}
				if fi, statErr := os.Stat(variant); statErr == nil && fi.Size() > 0 {
					w.Header().Set("Content-Type", "image/webp")
					http.ServeFile(w, r, variant)
					return
				}
			}
			http.ServeFile(w, r, local) //nolint:gosec // G703 FP: a poster copy the record names, only ever one under the server's own trash-posters folder
			return
		}
		if err := urlvalidator.ValidateRedirectURL(sourceURL); err != nil {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, sourceURL, http.StatusFound)
	}
}
