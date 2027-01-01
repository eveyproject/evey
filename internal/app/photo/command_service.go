package photo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eveyproject/evey/internal/app/prunehold"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/photo"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/scanindex"
	"github.com/eveyproject/evey/internal/pkg/sysinfo"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type CommandService struct {
	repo photo.CommandRepo
	// scanReads is the read subset the scan reconciliation needs; both halves
	// come from the same concrete repository, the split only narrows what each
	// call site can reach (ADR-0009).
	scanReads photo.QueryRepo
	bus       shared.EventBus
	libRepo   library.LibraryQueryRepo
	scanner   photo.PhotoScanner
	// pruneHold: see the music twin.
	pruneHold *prunehold.Hold
}

func NewCommandService(repo photo.Repository, bus shared.EventBus, libRepo library.LibraryQueryRepo, scanner photo.PhotoScanner) *CommandService {
	return &CommandService{repo: repo, scanReads: repo, bus: bus, libRepo: libRepo, scanner: scanner, pruneHold: prunehold.New(bus)}
}

// WithPruneHold shares a mass-disappearance guard with the other scans.
func (s *CommandService) WithPruneHold(h *prunehold.Hold) *CommandService {
	if h != nil {
		s.pruneHold = h
	}
	return s
}

type photoJob struct {
	path    string
	size    int64
	name    string
	mime    string
	dir     string
	hash    string
	modTime time.Time
}

func (s *CommandService) ScanDirectory(ctx context.Context, libraryID, dir string) (int, error) {
	ctx, span := tracing.StartSpan(ctx, "app.photo.ScanDirectory")
	defer span.End()
	// root is the library path that contains dir: a scan of one of its
	// subfolders is still judged against the whole root by the prune guard.
	root := dir
	if s.libRepo != nil {
		lib, err := s.libRepo.GetByID(ctx, shared.LibraryID(libraryID))
		if err != nil {
			return 0, fmt.Errorf("library %s not found: %w", libraryID, err)
		}
		if lib != nil {
			root = prunehold.EnclosingRoot(lib.Paths, dir)
		}
	}

	entries, idx, err := s.loadPhotoIndex(ctx, libraryID)
	if err != nil {
		return 0, err
	}

	seen := make(map[string]bool)
	movedIDs := make(map[string]bool)
	jobs, walkErr := s.buildPhotoJobs(ctx, dir, idx, seen, movedIDs)
	total := s.processPhotoJobs(ctx, libraryID, jobs)
	// Prune rows whose file is gone - but ONLY off a walk that completed
	// (same contract, guards and reasons as the music scan's
	// pruneMissingTracks; until 2026-08-26 neither branch ever pruned).
	if walkErr == nil && ctx.Err() == nil {
		s.pruneMissingPhotos(ctx, libraryID, root, dir, entries, seen, movedIDs)
	}
	return total, walkErr
}

// pruneMissingPhotos deletes the rows under dir whose file the walk did not
// report AND whose absence the scanner confirms - see the music twin for the
// full rationale (the Exists re-check keeps a transient walk error from
// reading as a user deletion).
func (s *CommandService) pruneMissingPhotos(ctx context.Context, libraryID, root, dir string, entries []scanindex.Summary, seen, movedIDs map[string]bool) {
	prefix := strings.TrimSuffix(dir, string(os.PathSeparator)) + string(os.PathSeparator)
	// Safety net against a degraded mount wiping the catalog - see the music
	// twin (pruneMissingTracks) for the full rationale: a walk that saw ZERO
	// files while rows remain under this root is a dropped mount, not a mass
	// deletion, and pruning here would erase non-regenerable rows.
	if len(seen) == 0 {
		for _, e := range entries {
			if strings.HasPrefix(e.Path, prefix) {
				slog.WarnContext(ctx, "photo scan: prune skipped, walk saw no files but the library still has rows here (likely a degraded mount); refusing to delete the catalog", slog.String("dir", dir))
				s.pruneHold.Abandon(libraryID, dir)
				return
			}
		}
	}
	partial := filepath.Clean(root) != filepath.Clean(dir)
	rootPrefix := strings.TrimSuffix(root, string(os.PathSeparator)) + string(os.PathSeparator)
	var gone, goneElsewhere []string
	total := 0
	for _, e := range entries {
		if ctx.Err() != nil {
			s.pruneHold.Abandon(libraryID, dir)
			return
		}
		if !strings.HasPrefix(e.Path, rootPrefix) {
			continue // another root of a multi-path library - not this walk's to judge
		}
		total++
		if !strings.HasPrefix(e.Path, prefix) {
			// Under the root but outside the walked folder: the walk cannot
			// vouch for it, so only its presence on disk counts toward the
			// root's share of missing files. It is never deleted here.
			if !s.scanner.Exists(e.Path) {
				goneElsewhere = append(goneElsewhere, e.ID)
			}
			continue
		}
		if seen[e.Path] || movedIDs[e.ID] {
			continue
		}
		if s.scanner.Exists(e.Path) {
			continue // the walk missed it but the file is on disk - keep it
		}
		gone = append(gone, e.ID)
	}
	// Same mass-disappearance guard as the video prune: past 5 % of the root
	// (and 20 files) the set is held until an admin confirms it. A scan of a
	// subfolder is measured over the whole root and never deletes under a
	// held root, so a lost branch cannot be pruned one folder at a time.
	if partial {
		if !s.pruneHold.JudgePartial(ctx, libraryID, root, total, append(goneElsewhere, gone...)) {
			return
		}
	} else if !s.pruneHold.Judge(ctx, libraryID, dir, total, gone) {
		return
	}
	if len(gone) == 0 {
		return
	}
	// One statement for the whole set (see the music twin). Fail closed: on
	// error the rows remain, so no removal event goes out.
	if err := s.repo.DeleteByIDs(ctx, gone); err != nil {
		slog.WarnContext(ctx, "photo scan: batch prune failed", slog.String("dir", dir), slog.Int("candidates", len(gone)), slog.Any("err", err))
		return
	}
	for _, id := range gone {
		if pubErr := s.bus.Publish(ctx, photo.PhotoRemoved{PhotoID: id, LibraryID: shared.LibraryID(libraryID), OccurredAt: time.Now()}); pubErr != nil {
			slog.WarnContext(ctx, "photo: PhotoRemoved publish failed", slog.String("photoID", id), slog.Any("err", pubErr))
		}
	}
	slog.InfoContext(ctx, "photo scan: pruned photos whose files are gone", slog.Int("removed", len(gone)), slog.String("dir", dir))
}

// loadPhotoIndex preloads every photo row for the library into a
// scanindex keyed by file path and (when available) content hash. The
// hash lookup drives the "moved file, same content" fast path so a
// rename doesn't trigger a full re-upsert.
func (s *CommandService) loadPhotoIndex(ctx context.Context, libraryID string) ([]scanindex.Summary, *scanindex.Index, error) {
	existing, err := s.scanReads.ListAllByLibrary(ctx, shared.LibraryID(libraryID))
	if err != nil {
		return nil, nil, fmt.Errorf("list existing photos: %w", err)
	}
	entries := make([]scanindex.Summary, len(existing))
	for i := range existing {
		p := &existing[i]
		entries[i] = scanindex.Summary{
			ID:      p.ID,
			Path:    p.FilePath,
			Size:    p.FileSize,
			ModTime: p.ModTime,
			Hash:    p.FileHash,
		}
	}
	return entries, scanindex.New(entries), nil
}

// buildPhotoJobs walks the library directory and returns the slice of
// photos that need full processing. Unchanged files (same path+size+
// mtime at µs precision) are skipped; moved files (known hash, new
// path) are updated in-place and also skipped.
func (s *CommandService) buildPhotoJobs(ctx context.Context, dir string, idx *scanindex.Index, seen, movedIDs map[string]bool) ([]photoJob, error) {
	var jobs []photoJob
	walkErr := s.scanner.WalkImageFiles(ctx, dir, func(f photo.ScannedImageFile) error {
		seen[f.Path] = true
		if f.TargetMissing {
			// The link is there, its target does not answer: seen, so the
			// row stays, and neither read nor updated.
			return nil
		}
		if _, unchanged := idx.Unchanged(f.Path, f.Size, f.ModTime); unchanged {
			return nil
		}

		hash, hashErr := s.scanner.ComputeHash(f.Path)
		if hashErr != nil {
			slog.WarnContext(ctx, "photo hash error", slog.String("path", f.Path), slog.Any("err", hashErr))
		}

		if id, asLink := idx.RecordedAsLink(f.Path, f.LinkSize, f.LinkModTime, hash); asLink {
			if updateErr := s.repo.UpdateFileStat(ctx, id, f.Size, f.ModTime); updateErr != nil {
				slog.WarnContext(ctx, "photo update size and date", slog.String("id", id), slog.Any("err", updateErr))
			}
			return nil
		}
		if movedID, isMove := idx.Moved(f.Path, hash, s.scanner.Exists); isMove {
			// The row survives at its NEW path - exclude it from the prune pass.
			movedIDs[movedID] = true
			if updateErr := s.repo.UpdateFilePath(ctx, movedID, f.Path, albumOf(dir, f.Path), f.ModTime); updateErr != nil {
				slog.WarnContext(ctx, "photo update path", slog.String("id", movedID), slog.Any("err", updateErr))
			}
			return nil
		}

		jobs = append(jobs, photoJob{path: f.Path, size: f.Size, name: filepath.Base(f.Path), mime: f.MimeType, dir: dir, hash: hash, modTime: f.ModTime})
		return nil
	})
	return jobs, walkErr
}

// processPhotoJobs fans the photo jobs out across sysinfo.CPUBudget() workers
// (the cgroup CPU quota when one is set, else runtime.NumCPU()) with
// per-goroutine panic recovery. Each worker reads EXIF when applicable,
// computes album from the relative subdir, upserts the row, and
// publishes a PhotoAdded event.
func (s *CommandService) processPhotoJobs(ctx context.Context, libraryID string, jobs []photoJob) int {
	var total atomic.Int64
	sem := make(chan struct{}, sysinfo.CPUBudget())
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j photoJob) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					slog.ErrorContext(ctx, "photo: scan goroutine panic", slog.Any("recover", r), slog.String("path", j.path))
				}
			}()
			if ctx.Err() != nil {
				return
			}
			if s.processOnePhoto(ctx, libraryID, j) {
				total.Add(1)
			}
		}(j)
	}
	wg.Wait()
	return int(total.Load())
}

// processOnePhoto handles a single job: EXIF, dimensions, album, upsert,
// event publish. Returns true when the row was successfully created and
// the event emitted.
func (s *CommandService) processOnePhoto(ctx context.Context, libraryID string, j photoJob) bool {
	var takenAt *time.Time
	var cameraModel string
	if j.mime == "image/jpeg" {
		if raw, readErr := s.scanner.ReadFile(j.path); readErr == nil {
			takenAt, cameraModel = readExifData(raw)
		}
	}

	title := strings.TrimSuffix(j.name, filepath.Ext(j.name))
	album := albumOf(j.dir, j.path)

	width, height := s.scanner.ImageDimensions(j.path)

	// Compute a blurhash placeholder so the gallery grid renders a coloured
	// preview before the full image streams in. Best-effort: an unsupported
	// codec (e.g. HEIC without lib support) returns an error and we just
	// skip the field - the row still ingests, the gallery falls back to
	// the surface background.
	blurhash, _ := computePhotoBlurhash(j.path) //nolint:errcheck // empty placeholder on failure is acceptable

	p, err := photo.NewPhoto(
		shared.LibraryID(libraryID), j.path, j.size, j.modTime,
		photo.WithTitle(title),
		photo.WithHash(j.hash),
		photo.WithMimeType(j.mime),
		photo.WithDimensions(width, height),
		photo.WithAlbum(album),
		photo.WithTakenAt(takenAt),
		photo.WithCameraModel(cameraModel),
		photo.WithBlurhash(blurhash),
	)
	if err != nil {
		slog.WarnContext(ctx, "photo scan: NewPhoto failed", slog.String("path", j.path), slog.Any("err", err))
		return false
	}

	if upsertErr := s.repo.Upsert(ctx, *p); upsertErr != nil {
		slog.WarnContext(ctx, "photo upsert failed", slog.String("path", j.path), slog.Any("err", upsertErr))
		return false
	}
	if pubErr := s.bus.Publish(ctx, photo.PhotoAdded{LibraryID: shared.LibraryID(libraryID), PhotoID: p.ID, Path: j.path, Title: title, Album: album, OccurredAt: time.Now()}); pubErr != nil {
		slog.WarnContext(ctx, "photo scan: PhotoAdded publish failed", slog.String("path", j.path), slog.Any("err", pubErr))
	}
	return true
}

func (s *CommandService) DeletePhoto(ctx context.Context, photoID string) error {
	ctx, span := tracing.StartSpan(ctx, "app.photo.DeletePhoto")
	defer span.End()
	p, err := s.scanReads.GetByID(ctx, photoID)
	if err != nil && !errors.Is(err, shared.ErrNotFound) {
		return fmt.Errorf("CommandService.DeletePhoto: %w", err)
	}
	var libraryID shared.LibraryID
	if p != nil {
		libraryID = p.LibraryID
	}
	if err := s.repo.Delete(ctx, photoID); err != nil {
		return fmt.Errorf("CommandService.DeletePhoto: %w", err)
	}
	if pubErr := s.bus.Publish(ctx, photo.PhotoRemoved{PhotoID: photoID, LibraryID: libraryID, OccurredAt: time.Now()}); pubErr != nil {
		slog.WarnContext(ctx, "photo: PhotoRemoved publish failed", slog.String("photoID", photoID), slog.Any("err", pubErr))
	}
	return nil
}

// albumOf is the album a photo belongs to: its folder relative to the scan
// root (so two folders with the same name at different depths stay two
// albums), empty for a file at the root. Shared by the new-file and the
// moved-file paths, so a move between folders changes the album the way a
// fresh scan would have set it.
func albumOf(dir, path string) string {
	parentDir := filepath.Dir(path)
	if parentDir == dir {
		return ""
	}
	album := strings.TrimPrefix(parentDir, dir)
	return strings.TrimPrefix(album, string(filepath.Separator))
}
