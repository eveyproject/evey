package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// The trash by the list: what a confirmation shows before a bulk move, the
// move itself, and its undo. One call for a whole selection, so an
// administrator who trashes two hundred files sends a handful of requests,
// not hundreds.

// MaxTrashBatch bounds one preview, one bulk move and one bulk restore.
const MaxTrashBatch = 200

// ErrTrashBatchSize is a list that is empty or longer than MaxTrashBatch.
var ErrTrashBatchSize = errors.New("1 to 200 entries are required")

// TrashState says whether an item can go to the trash.
type TrashState string

const (
	TrashOK             TrashState = "ok"
	TrashNotFound       TrashState = "not_found"
	TrashNoFile         TrashState = "no_file"
	TrashOutsideLibrary TrashState = "outside_library"
)

// TrashCandidate is one item as the server knows it, for the confirmation
// of a move to the trash. The quality fields are zero when unknown.
type TrashCandidate struct {
	ID    string
	State TrashState
	Title string
	Year  int
	Path  string
	Size  int64
	// Height and VideoCodec are the first video stream's; HDR is "HDR"
	// (PQ), "HLG" or empty. Bitrate is the file's, in bits per second.
	Height     int
	VideoCodec string
	HDR        string
	Bitrate    int64
	// AudioCodec and Channels are the default audio stream's, else the first.
	AudioCodec string
	Channels   int
}

func checkTrashBatch(n int) error {
	if n == 0 || n > MaxTrashBatch {
		return ErrTrashBatchSize
	}
	return nil
}

// itemsByID reads the items in one query when the read repo is wired, else
// one by one, which the batch size bounds. An unknown id is absent.
func (s *CommandService) itemsByID(ctx context.Context, ids []string) (map[string]*library.MediaItem, error) {
	out := make(map[string]*library.MediaItem, len(ids))
	if s.mediaQuery != nil {
		typed := make([]shared.MediaItemID, len(ids))
		for i, id := range ids {
			typed[i] = shared.MediaItemID(id)
		}
		items, err := s.mediaQuery.GetByIDs(ctx, typed)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			out[string(it.ID)] = it
		}
		return out, nil
	}
	for _, id := range ids {
		it, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(id))
		if errors.Is(err, shared.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = it
	}
	return out, nil
}

// PreviewTrash describes each id for the confirmation of a bulk move, in the
// order asked, repeats dropped: the item, its file and quality, and whether
// TrashMediaItem would take it. Nothing is moved.
func (s *CommandService) PreviewTrash(ctx context.Context, ids []string) ([]TrashCandidate, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.PreviewTrash")
	defer span.End()
	if err := checkTrashBatch(len(ids)); err != nil {
		return nil, err
	}
	items, err := s.itemsByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("CommandService.PreviewTrash: %w", err)
	}
	libs, err := s.scan.libQueries.List(ctx, library.ListLibrariesFilter{})
	if err != nil {
		return nil, fmt.Errorf("CommandService.PreviewTrash: libraries: %w", err)
	}
	roots := make(map[shared.LibraryID][]string, len(libs))
	for _, l := range libs {
		roots[l.ID] = l.Paths
	}
	playable := make([]shared.MediaItemID, 0, len(items))
	for _, it := range items {
		if it.IsPlayable() {
			playable = append(playable, it.ID)
		}
	}
	streams, err := s.scan.mediaStreams.GetByMediaItemIDs(ctx, playable)
	if err != nil {
		return nil, fmt.Errorf("CommandService.PreviewTrash: streams: %w", err)
	}

	seen := make(map[string]bool, len(ids))
	out := make([]TrashCandidate, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		c := TrashCandidate{ID: id, State: TrashNotFound}
		if it := items[id]; it != nil {
			c.Title = it.Title
			if it.Catalog != nil && it.Catalog.Year != nil {
				c.Year = *it.Catalog.Year
			}
			switch {
			case !it.IsPlayable():
				c.State = TrashNoFile
			case libraryRootOf(roots[it.LibraryID], it.File.Path) == "":
				c.State = TrashOutsideLibrary
			default:
				c.State = TrashOK
			}
			if it.File != nil {
				c.Path, c.Size, c.Bitrate = it.File.Path, it.File.Size, it.File.BitrateBps()
				describeStreams(&c, streams[it.ID])
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// describeStreams fills the quality of a candidate from its probed streams.
func describeStreams(c *TrashCandidate, streams []*library.MediaStream) {
	var audio *library.MediaStream
	video := false
	for _, st := range streams {
		switch st.StreamType {
		case library.Video:
			if video {
				continue
			}
			video = true
			c.VideoCodec = st.Codec
			if st.Height != nil {
				c.Height = *st.Height
			}
			if st.ColorTransfer != nil {
				switch *st.ColorTransfer {
				case "smpte2084":
					c.HDR = "HDR"
				case "arib-std-b67":
					c.HDR = "HLG"
				}
			}
		case library.Audio:
			if audio == nil || (st.IsDefault && !audio.IsDefault) {
				audio = st
			}
		}
	}
	if audio != nil {
		c.AudioCodec = audio.Codec
		if audio.Channels != nil {
			c.Channels = *audio.Channels
		}
	}
}

// TrashOutcome is what moving one item of a batch did.
type TrashOutcome struct {
	ID     string
	Result TrashResult
	Err    error
}

// TrashMediaItems moves each item to the trash, one after the other and in
// the order asked, repeats dropped. One at a time on purpose: each is a move
// on the library's disk. A refusal does not stop the rest, and the caller
// leaving does not either.
func (s *CommandService) TrashMediaItems(ctx context.Context, ids []string) ([]TrashOutcome, error) {
	return s.TrashMediaItemsWith(ctx, ids, TrashBatchContext{})
}

// TrashMediaItemsWith is TrashMediaItems with what each move is recorded
// with. A reason the trash does not know refuses the whole call.
func (s *CommandService) TrashMediaItemsWith(ctx context.Context, ids []string, bc TrashBatchContext) ([]TrashOutcome, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.TrashMediaItems")
	defer span.End()
	if err := checkTrashBatch(len(ids)); err != nil {
		return nil, err
	}
	if !library.ValidTrashReason(bc.Reason) {
		return nil, ErrTrashReason
	}
	ctx = context.WithoutCancel(ctx)
	seen := make(map[string]bool, len(ids))
	out := make([]TrashOutcome, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		res, err := s.TrashMediaItemWith(ctx, id, TrashContext{Reason: bc.Reason, KeptID: bc.Kept[id], Actor: bc.Actor})
		if err != nil {
			slog.WarnContext(ctx, "library: move to the trash refused", slog.String("mediaItemID", id), slog.Any("err", err))
		}
		out = append(out, TrashOutcome{ID: id, Result: res, Err: err})
	}
	return out, nil
}

// RestoreOutcome is what restoring one trashed file of a batch did.
type RestoreOutcome struct {
	TrashedPath  string
	RestoredPath string
	Err          error
}

// RestoreTrashedFiles moves each trashed file back where it was, then scans
// each library that got a file back once, however many files it got.
func (s *CommandService) RestoreTrashedFiles(ctx context.Context, trashedPaths []string) ([]RestoreOutcome, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.RestoreTrashedFiles")
	defer span.End()
	if err := checkTrashBatch(len(trashedPaths)); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	libs, err := s.scan.libQueries.List(ctx, library.ListLibrariesFilter{})
	if err != nil {
		return nil, fmt.Errorf("CommandService.RestoreTrashedFiles: %w", err)
	}
	seen := make(map[string]bool, len(trashedPaths))
	touched := map[string]bool{}
	out := make([]RestoreOutcome, 0, len(trashedPaths))
	for _, p := range trashedPaths {
		if seen[p] {
			continue
		}
		seen[p] = true
		dest, libID, err := restoreFile(ctx, libs, p)
		if err == nil {
			touched[libID] = true
			s.forgetTrash(ctx, p)
		}
		out = append(out, RestoreOutcome{TrashedPath: p, RestoredPath: dest, Err: err})
	}
	for libID := range touched {
		s.scanAfterRestore(ctx, libID)
	}
	return out, nil
}
