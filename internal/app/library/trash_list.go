package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// TrashedFile is one file an administrator moved to a library's trash, with
// the subtitles and .nfo that followed it counted in.
type TrashedFile struct {
	// Path is where the file is now, inside <library root>/.evey-trash.
	Path string
	// OriginalPath is where it was, and where a restore puts it back.
	OriginalPath string
	LibraryID    string
	LibraryName  string
	// Size is the file alone; CompanionSize adds up the Companions files
	// beside it that leave with it.
	Size          int64
	Companions    int
	CompanionSize int64
	// TrashedAt is when the file entered the trash, as far as the disk
	// tells: the date its entry last changed. The record's date when it has
	// one.
	TrashedAt time.Time
	// Record is what the server kept of the file when it moved it; nil for
	// a file trashed before records were kept, or put there by hand.
	Record *library.TrashRecord
}

// PurgeFailure is a trashed file that could not be deleted, and why.
type PurgeFailure struct {
	Path string
	Err  error
}

// PurgeResult is what an emptying of the trash deleted from disk.
type PurgeResult struct {
	Purged     []string
	FreedBytes int64
	Failed     []PurgeFailure
}

// ErrPurgeNotInTrash is a path that is not a file inside the trash of one of
// the libraries: emptying only ever deletes there.
var ErrPurgeNotInTrash = errors.New("path is not a file in a library trash")

// ListTrash reads the trash of every library: what TrashMediaItem moved there
// and nobody restored or deleted since. A file still being copied in (a move
// across disks) is not listed until it is whole. Largest first.
func (s *CommandService) ListTrash(ctx context.Context) ([]TrashedFile, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.ListTrash")
	defer span.End()
	libs, err := s.scan.libQueries.List(ctx, library.ListLibrariesFilter{})
	if err != nil {
		return nil, fmt.Errorf("CommandService.ListTrash: %w", err)
	}
	files := listTrash(ctx, libs)
	s.attachRecords(ctx, libs, files)
	return files, nil
}

// listTrash walks <root>/.evey-trash of every library root once. A root two
// libraries share is read for the first of them only.
func listTrash(ctx context.Context, libs []*library.Library) []TrashedFile {
	var out []TrashedFile
	seen := map[string]bool{}
	for _, l := range libs {
		for _, root := range l.Paths {
			root = filepath.Clean(root)
			if root == "/" || root == "." || seen[root] {
				continue
			}
			seen[root] = true
			out = append(out, walkTrash(ctx, root, string(l.ID), l.Name)...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Size+out[i].CompanionSize, out[j].Size+out[j].CompanionSize
		if a != b {
			return a > b
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// walkTrash lists one root's trash, folder by folder, so the subtitles and
// .nfo of a video are folded into its entry. Links are never followed and
// only regular files count: the trash holds what Evey moved there.
func walkTrash(ctx context.Context, root, libID, libName string) []TrashedFile {
	trash := filepath.Join(root, TrashDirName)
	if !isRealDir(trash) {
		return nil
	}
	var out []TrashedFile
	walkErr := filepath.WalkDir(trash, func(dir string, d fs.DirEntry, err error) error {
		if err != nil {
			if dir == trash {
				return fs.SkipAll
			}
			// A folder that cannot be read is skipped; the rest is still listed.
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if !d.IsDir() {
			return nil
		}
		entries, rerr := os.ReadDir(dir)
		if rerr != nil {
			return nil //nolint:nilerr // same: skip what cannot be read
		}
		out = append(out, trashedIn(root, dir, libID, libName, entries)...)
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		slog.WarnContext(ctx, "library: trash folder could not be read", slog.String("folder", trash), slog.Any("err", walkErr))
	}
	return out
}

// trashedIn turns one trash folder's files into entries: every file that is
// not the companion of another is an entry, and its companions add to it.
func trashedIn(root, dir, libID, libName string, entries []fs.DirEntry) []TrashedFile {
	type file struct {
		name string
		info fs.FileInfo
	}
	var files []file
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasSuffix(e.Name(), partialSuffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, file{name: e.Name(), info: info})
	}
	names := make([]string, len(files))
	index := make(map[string]int, len(files))
	for i, f := range files {
		names[i] = f.name
		index[f.name] = i
	}
	owner := make([]int, len(files))
	for i := range owner {
		owner[i] = -1
	}
	for i, f := range files {
		if isCompanion(f.name) {
			continue
		}
		for _, c := range companionsOf(names, f.name) {
			owner[index[c]] = i
		}
	}
	rel, err := filepath.Rel(filepath.Join(root, TrashDirName), dir)
	if err != nil {
		return nil
	}
	at := map[int]int{}
	var out []TrashedFile
	for i, f := range files {
		if owner[i] >= 0 {
			continue
		}
		at[i] = len(out)
		out = append(out, TrashedFile{
			Path:         filepath.Join(dir, f.name),
			OriginalPath: filepath.Join(root, rel, f.name),
			LibraryID:    libID,
			LibraryName:  libName,
			Size:         f.info.Size(),
			TrashedAt:    changeTime(f.info),
		})
	}
	for i, f := range files {
		if owner[i] < 0 {
			continue
		}
		e := &out[at[owner[i]]]
		e.Companions++
		e.CompanionSize += f.info.Size()
	}
	return out
}

// PurgeTrash deletes trashed files from disk, for good: each path with the
// subtitles and .nfo beside it, then the trash folders left empty. all
// deletes everything ListTrash shows instead. A path outside a library trash
// is refused, never deleted; a file being copied in is left alone.
func (s *CommandService) PurgeTrash(ctx context.Context, paths []string, all bool) (PurgeResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.PurgeTrash")
	defer span.End()
	libs, err := s.scan.libQueries.List(ctx, library.ListLibrariesFilter{})
	if err != nil {
		return PurgeResult{}, fmt.Errorf("CommandService.PurgeTrash: %w", err)
	}
	if all {
		paths = paths[:0:0]
		for _, f := range listTrash(ctx, libs) {
			paths = append(paths, f.Path)
		}
	}
	// A deletion the administrator confirmed runs to its end even if the page
	// that asked is closed.
	ctx = context.WithoutCancel(ctx)
	var res PurgeResult
	for _, p := range paths {
		freed, perr := purgeOne(libs, p)
		if perr != nil {
			res.Failed = append(res.Failed, PurgeFailure{Path: p, Err: perr})
			slog.WarnContext(ctx, "library: trashed file could not be deleted", slog.String("file", p), slog.Any("err", perr))
			continue
		}
		res.Purged = append(res.Purged, p)
		res.FreedBytes += freed
		s.forgetTrash(ctx, p)
		slog.InfoContext(ctx, "library: trashed file deleted from disk", slog.String("file", p), slog.Int64("bytes", freed))
	}
	return res, nil
}

// trashPathOf splits a path into the trash folder it lies in and its place
// there: the path must be clean, absolute and strictly inside the
// .evey-trash of a library root. This reads the names only; purgeOne then
// opens the trash folder itself so no link on the way can lead out of it.
func trashPathOf(libs []*library.Library, path string) (trash, rel string) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean != path {
		return "", ""
	}
	root := ""
	for _, l := range libs {
		if r := libraryRootOf(l.Paths, clean); len(r) > len(root) {
			root = r
		}
	}
	if root == "" {
		return "", ""
	}
	trash = filepath.Join(root, TrashDirName)
	rel, err := filepath.Rel(trash, clean)
	if err != nil || outside(rel) {
		return "", ""
	}
	return trash, rel
}

// isRealDir reports a folder that is not a link to one.
func isRealDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.IsDir()
}

// purgeOne deletes one trashed file and its companions, and returns the bytes
// freed. Everything goes through the trash folder opened as a root: a link
// planted anywhere under it cannot take a deletion outside, and the check of
// the file and its removal see the same file.
func purgeOne(libs []*library.Library, path string) (int64, error) {
	trash, rel := trashPathOf(libs, path)
	if trash == "" || strings.HasSuffix(rel, partialSuffix) || !isRealDir(trash) {
		return 0, ErrPurgeNotInTrash
	}
	root, err := os.OpenRoot(trash)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cErr := root.Close(); cErr != nil {
			slog.Debug("library: close trash folder", slog.String("folder", trash), slog.Any("err", cErr))
		}
	}()
	info, err := root.Lstat(rel)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, ErrPurgeNotInTrash
	}
	dir, name := filepath.Dir(rel), filepath.Base(rel)
	// Read before the removal: the folder may go with its last file. A
	// failed read only means no companion is looked for.
	entries, rdErr := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if rdErr != nil {
		entries = nil
	}
	if err := root.Remove(rel); err != nil {
		return 0, err
	}
	freed := info.Size()
	sizes := make(map[string]int64, len(entries))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		names = append(names, e.Name())
		if ci, ierr := e.Info(); ierr == nil {
			sizes[e.Name()] = ci.Size()
		}
	}
	for _, c := range companionsOf(names, name) {
		if rmErr := root.Remove(filepath.Join(dir, c)); rmErr != nil {
			slog.Warn("library: companion file left in the trash", slog.String("file", filepath.Join(trash, dir, c)), slog.Any("err", rmErr))
			continue
		}
		freed += sizes[c]
	}
	// Folders the deletion emptied go too; the trash folder itself stays.
	// Remove refuses a folder that still holds something.
	for d := dir; d != "."; d = filepath.Dir(d) {
		if root.Remove(d) != nil {
			break
		}
	}
	return freed, nil
}
