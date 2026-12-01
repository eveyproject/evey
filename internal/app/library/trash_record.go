package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// The record of a trashed file. The item's row is deleted when its file goes
// to the trash, and with it the title, the artwork and every reason to know
// why the file is there. A record keeps that, with a copy of the poster,
// until the file is restored or deleted for good. The move is what the
// administrator asked for: a record that cannot be written is logged, never
// a reason to refuse or undo the move.

// ErrTrashReason is a reason the trash does not know.
var ErrTrashReason = errors.New("the reason must be duplicate, duplicate_episode, manual or empty")

// PosterFinder finds the poster of a media item: the image file the server
// holds, and the address its provider serves it at. Either may be empty.
type PosterFinder interface {
	PosterOf(ctx context.Context, mediaItemID string) (localPath, sourceURL string)
}

// TrashActor is who asked for a move to the trash.
type TrashActor struct {
	UserID   string
	Name     string
	PluginID string
}

// TrashContext is what a move to the trash is recorded with. KeptID is the
// media item kept instead of the trashed one; its file path is read from
// the server's own rows.
type TrashContext struct {
	Reason string
	KeptID string
	Actor  TrashActor
}

// TrashBatchContext is TrashContext for a list: Kept maps a trashed item to
// the item kept in its place.
type TrashBatchContext struct {
	Reason string
	Kept   map[string]string
	Actor  TrashActor
}

// WithTrashRecords makes the trash keep a record of each file it takes, with
// a copy of its poster under posterDir.
func (s *CommandService) WithTrashRecords(repo library.TrashRecordRepository, posters PosterFinder, posterDir string) {
	s.trashRecords, s.trashPosters, s.trashPosterDir = repo, posters, posterDir
}

// snapshotTrash reads, while the item still exists, what its record will
// say. The trashed path and the poster copy come with the move itself.
func (s *CommandService) snapshotTrash(ctx context.Context, item *library.MediaItem, tc TrashContext) *library.TrashRecord {
	if s.trashRecords == nil {
		return nil
	}
	rec := &library.TrashRecord{
		LibraryID: string(item.LibraryID), OriginalPath: item.File.Path, MediaItemID: string(item.ID),
		Title: item.Title, Reason: tc.Reason,
		TrashedByID: tc.Actor.UserID, TrashedBy: tc.Actor.Name, PluginID: tc.Actor.PluginID,
	}
	if !library.ValidTrashReason(rec.Reason) {
		rec.Reason = ""
	}
	described, posterOf := item, item
	switch item.Type {
	case library.MovieItem:
		rec.ItemType = "movie"
	case library.Episode:
		rec.ItemType = "episode"
		rec.Episode = indexOf(item)
		if series, season := s.seriesOf(ctx, item); series != nil {
			// An episode is known by its series: its ids, its year, and its
			// poster, which an episode seldom has one of.
			described, posterOf = series, series
			rec.SeriesTitle, rec.Season = series.Title, indexOf(season)
		}
	}
	if c := described.Catalog; c != nil {
		if c.Year != nil {
			rec.Year = *c.Year
		}
		rec.TmdbID, _ = strconv.Atoi(c.ProviderIDs["tmdb"])
		rec.ImdbID = c.ProviderIDs["imdb"]
	}
	if s.trashPosters != nil {
		rec.PosterPath, rec.PosterURL = s.trashPosters.PosterOf(ctx, string(posterOf.ID))
	}
	rec.KeptPath = s.keptPath(ctx, item, tc.KeptID)
	return rec
}

// seriesOf climbs from an episode to its series; season is nil for an
// episode that hangs under its series.
func (s *CommandService) seriesOf(ctx context.Context, episode *library.MediaItem) (series, season *library.MediaItem) {
	if episode.ParentID == "" {
		return nil, nil
	}
	parent, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(episode.ParentID))
	if err != nil {
		return nil, nil
	}
	if parent.Type == library.Series {
		return parent, nil
	}
	if parent.Type != library.Season || parent.ParentID == "" {
		return nil, nil
	}
	series, err = s.mediaItems.GetByID(ctx, shared.MediaItemID(parent.ParentID))
	if err != nil || series.Type != library.Series {
		return nil, parent
	}
	return series, parent
}

// keptPath is the file of the item kept instead, read from its row: a plain
// path under one of its library's folders, else nothing.
func (s *CommandService) keptPath(ctx context.Context, trashed *library.MediaItem, keptID string) string {
	if keptID == "" || keptID == string(trashed.ID) {
		return ""
	}
	kept, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(keptID))
	if err != nil || kept.File == nil || kept.File.Path == "" {
		return ""
	}
	lib, err := s.scan.libQueries.GetByID(ctx, kept.LibraryID)
	if err != nil {
		return ""
	}
	p := kept.File.Path
	if filepath.Clean(p) != p || libraryRootOf(lib.Paths, p) == "" {
		return ""
	}
	return p
}

// recordTrash writes the record of a file that has just reached the trash,
// with a copy of its poster. Best-effort: the file is already moved.
func (s *CommandService) recordTrash(ctx context.Context, rec *library.TrashRecord, trashedPath string) {
	if rec == nil || s.trashRecords == nil {
		return
	}
	rec.TrashedPath, rec.TrashedAt = trashedPath, time.Now()
	rec.PosterPath = s.copyPoster(ctx, rec.PosterPath, trashedPath)
	if err := s.trashRecords.Save(ctx, rec); err != nil {
		s.removePosterCopies(trashedPath)
		slog.WarnContext(ctx, "library: trashed file not recorded, it is listed without its title and reason",
			slog.String("file", trashedPath), slog.Any("err", err))
	}
}

// posterStem names the poster copy of a trashed path: a hash, so that no
// part of a path chosen by a file name reaches the data folder.
func (s *CommandService) posterStem(trashedPath string) string {
	sum := sha256.Sum256([]byte(trashedPath))
	return filepath.Join(s.trashPosterDir, hex.EncodeToString(sum[:]))
}

// copyPoster copies a poster file beside the server's data and returns the
// copy's path, empty when there is nothing to copy or the copy fails.
func (s *CommandService) copyPoster(ctx context.Context, src, trashedPath string) string {
	if src == "" || s.trashPosterDir == "" {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		return ""
	}
	// The same path trashed again starts from a clean slate.
	s.removePosterCopies(trashedPath)
	dst := s.posterStem(trashedPath) + ext
	if err := copyPosterFile(src, dst); err != nil {
		slog.DebugContext(ctx, "library: poster of a trashed file not kept", slog.String("poster", src), slog.Any("err", err))
		return ""
	}
	return dst
}

func copyPosterFile(src, dst string) (err error) {
	in, err := os.Open(src) //nolint:gosec // G304 FP: an artwork file path read from the server's own artwork rows
	if err != nil {
		return err
	}
	defer in.Close()
	if info, sErr := in.Stat(); sErr != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("poster %s is not a regular file", src)
	}
	if mkErr := os.MkdirAll(filepath.Dir(dst), 0o750); mkErr != nil {
		return mkErr
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640) //nolint:gosec // G304 FP: a hash name under the server's own trash-posters folder
	if err != nil {
		return err
	}
	defer func() {
		if cErr := out.Close(); err == nil {
			err = cErr
		}
		if err != nil {
			// A half-written copy is worse than none: the route would serve it.
			if rmErr := os.Remove(dst); rmErr != nil { //nolint:gosec // G703 FP: the copy this function has just created
				slog.Debug("library: half-written poster copy left behind", slog.String("poster", dst), slog.Any("err", rmErr))
			}
		}
	}()
	_, err = io.Copy(out, in)
	return err
}

// removePosterCopies deletes the poster copy of a trashed path and the
// resized variants made from it.
func (s *CommandService) removePosterCopies(trashedPath string) {
	if s.trashPosterDir == "" {
		return
	}
	matches, err := filepath.Glob(s.posterStem(trashedPath) + "*")
	if err != nil {
		return
	}
	for _, m := range matches {
		if rmErr := os.Remove(m); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			slog.Debug("library: poster of a trashed file left behind", slog.String("file", m), slog.Any("err", rmErr))
		}
	}
}

// forgetTrash drops the records and poster copies of files that left the
// trash, restored or deleted.
func (s *CommandService) forgetTrash(ctx context.Context, trashedPaths ...string) {
	if s.trashRecords == nil || len(trashedPaths) == 0 {
		return
	}
	for _, p := range trashedPaths {
		s.removePosterCopies(p)
	}
	if err := s.trashRecords.Delete(ctx, trashedPaths); err != nil {
		slog.WarnContext(ctx, "library: records of files that left the trash not removed", slog.Any("err", err))
	}
}

// attachRecords gives each listed file its record, and drops the records
// whose file is proven gone (deleted by hand): a record is never listed
// without its file. A trash folder that cannot be read proves nothing, so
// its records stay.
func (s *CommandService) attachRecords(ctx context.Context, libs []*library.Library, files []TrashedFile) {
	if s.trashRecords == nil {
		return
	}
	records, err := s.trashRecords.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "library: trash records not read, the trash is listed without them", slog.Any("err", err))
		return
	}
	byPath := make(map[string]*library.TrashRecord, len(records))
	for _, rec := range records {
		byPath[rec.TrashedPath] = rec
	}
	for i := range files {
		if rec := byPath[files[i].Path]; rec != nil {
			files[i].Record = rec
			if !rec.TrashedAt.IsZero() {
				files[i].TrashedAt = rec.TrashedAt
			}
			delete(byPath, files[i].Path)
		}
	}
	var gone []string
	for path := range byPath {
		if _, pending := s.trashPendingPath(path); pending {
			continue
		}
		if trash, _ := trashPathOf(libs, path); trash != "" && isRealDir(trash) && fileGone(path) {
			gone = append(gone, path)
		}
	}
	s.forgetTrash(ctx, gone...)
}

// trashPendingPath reports a trashed path whose copy is still running.
func (s *CommandService) trashPendingPath(path string) (string, bool) {
	found := ""
	s.trashPending.Range(func(id, dest any) bool {
		if dest == path {
			found, _ = id.(string)
			return false
		}
		return true
	})
	return found, found != ""
}

// TrashedPoster finds the poster kept for a trashed file: the copy's path,
// else the provider's address. It reads the record only, never the trashed
// file, and answers for nothing but a path inside a library trash.
func (s *CommandService) TrashedPoster(ctx context.Context, trashedPath string) (localPath, sourceURL string, err error) {
	if s.trashRecords == nil {
		return "", "", shared.ErrNotFound
	}
	libs, err := s.scan.libQueries.List(ctx, library.ListLibrariesFilter{})
	if err != nil {
		return "", "", fmt.Errorf("CommandService.TrashedPoster: %w", err)
	}
	if trash, _ := trashPathOf(libs, trashedPath); trash == "" {
		return "", "", ErrPurgeNotInTrash
	}
	rec, err := s.trashRecords.Get(ctx, trashedPath)
	if err != nil {
		return "", "", err
	}
	// Only a copy this service made is served as a file.
	if rec.PosterPath != "" && strings.HasPrefix(rec.PosterPath, s.posterStem(trashedPath)) {
		if info, sErr := os.Lstat(rec.PosterPath); sErr == nil && info.Mode().IsRegular() {
			return rec.PosterPath, rec.PosterURL, nil
		}
	}
	if rec.PosterURL == "" {
		return "", "", shared.ErrNotFound
	}
	return "", rec.PosterURL, nil
}
