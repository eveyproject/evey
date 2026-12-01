package library

import (
	"context"
	"time"
)

// Reasons a file is put in the trash, as its record keeps them.
const (
	TrashReasonDuplicate        = "duplicate"
	TrashReasonDuplicateEpisode = "duplicate_episode"
	TrashReasonManual           = "manual"
)

// ValidTrashReason reports a reason a record may carry; empty is "not given".
func ValidTrashReason(reason string) bool {
	switch reason {
	case "", TrashReasonDuplicate, TrashReasonDuplicateEpisode, TrashReasonManual:
		return true
	}
	return false
}

// TrashRecord is what the server knew of a file when it moved it to a
// library trash: the item's row is deleted with the move, so the title, the
// reason and the poster live here until the file is restored or deleted.
type TrashRecord struct {
	// TrashedPath is where the file is now, inside <library root>/.evey-trash.
	TrashedPath  string
	LibraryID    string
	OriginalPath string
	// MediaItemID is the item the file belonged to; its row is gone.
	MediaItemID string
	// ItemType is "movie", "episode" or empty.
	ItemType string
	Title    string
	Year     int
	// SeriesTitle, Season and Episode are set for an episode.
	SeriesTitle string
	Season      int
	Episode     int
	// TmdbID and ImdbID are the film's, or the series' for an episode.
	TmdbID int
	ImdbID string
	Reason string
	// KeptPath is the file kept instead, for the duplicate reasons.
	KeptPath string
	// TrashedByID and TrashedBy are the administrator's id and name;
	// PluginID is set when the request came with a plugin token.
	TrashedByID string
	TrashedBy   string
	PluginID    string
	// PosterPath is a copy of the poster under the server's data folder,
	// PosterURL the address the provider serves it at; either may be empty.
	PosterPath string
	PosterURL  string
	TrashedAt  time.Time
}

// HasPoster reports a record a poster can be served for.
func (r *TrashRecord) HasPoster() bool {
	return r != nil && (r.PosterPath != "" || r.PosterURL != "")
}

// TrashRecordRepository stores one record per trashed file.
type TrashRecordRepository interface {
	// Save writes the record of a trashed path, replacing one already there.
	Save(ctx context.Context, rec *TrashRecord) error
	// Get returns the record of a trashed path, shared.ErrNotFound when none.
	Get(ctx context.Context, trashedPath string) (*TrashRecord, error)
	List(ctx context.Context) ([]*TrashRecord, error)
	// Delete removes the records of these paths; a path without one is fine.
	Delete(ctx context.Context, trashedPaths []string) error
}
