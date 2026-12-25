package httpapi

import (
	"cmp"
	"context"
	"errors"
	"slices"

	appplaylist "github.com/eveyproject/evey/internal/app/playlist"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainplayback "github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/playlist"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// What follows a title cast from a playlist. Same order as the apps
// (packages/client playlistPlayback.ts): a series or a season is one entry and
// stands for its episodes, the specials after the numbered seasons, and an
// entry this profile may not see is passed over.

// castPlaylistReader reads the playlist a cast was started from, for the
// profile its token names: another profile's playlist is not found.
type castPlaylistReader interface {
	GetItems(ctx context.Context, playlistID string, profileID shared.ProfileID) ([]*domainlibrary.MediaItem, []*playlist.PlaylistItem, error)
}

// castLibraryReader lists the seasons and episodes an entry stands for.
type castLibraryReader interface {
	GetMediaItem(ctx context.Context, id string) (*domainlibrary.MediaItem, error)
	ListMediaItems(ctx context.Context, filter domainlibrary.ListMediaItemsFilter) ([]*domainlibrary.MediaItem, error)
}

// CastSeriesTarget is the episode Play on a series starts for a profile.
type CastSeriesTarget interface {
	GetSeriesPlayTarget(ctx context.Context, profileID shared.ProfileID, seriesID shared.MediaItemID) (target domainplayback.SeriesEpisode, started, ok bool, err error)
}

const castChildrenLimit = 500

type castPlaylistWalk struct {
	library   castLibraryReader
	target    CastSeriesTarget
	resume    CastResumeReader
	profileID shared.ProfileID
	// allowed is the library and parental gate of the token's identity.
	allowed func(*domainlibrary.MediaItem) bool
}

// castNextInPlaylist returns the title after current and the entry it belongs
// to; nil when the playlist ends there, or is not this profile's.
func (h *hlsVODServe) castNextInPlaylist(ctx context.Context, profileID shared.ProfileID, playlistID, entryID string, current *domainlibrary.MediaItem, allowed func(*domainlibrary.MediaItem) bool) (*domainlibrary.MediaItem, string, error) {
	if h.castPlaylists == nil || h.castLibrary == nil {
		return nil, "", nil
	}
	resolved, rows, err := h.castPlaylists.GetItems(ctx, playlistID, profileID)
	if errors.Is(err, appplaylist.ErrNotOwner) || errors.Is(err, shared.ErrNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var entries []string
	for _, r := range rows {
		if r.MediaType != playlist.MediaTypeMusic {
			entries = append(entries, string(r.MediaItemID))
		}
	}
	// A smart playlist answers with the titles its rules match.
	for _, m := range resolved {
		entries = append(entries, string(m.ID))
	}
	at := slices.Index(entries, entryID)
	if at < 0 {
		return nil, "", nil
	}
	w := castPlaylistWalk{library: h.castLibrary, target: h.castSeriesTarget, resume: h.castResume, profileID: profileID, allowed: allowed}
	if entryID != string(current.ID) {
		next, err := w.after(ctx, entryID, current)
		if err != nil {
			return nil, "", err
		}
		if next != nil {
			return next, entryID, nil
		}
	}
	for _, id := range entries[at+1:] {
		next, err := w.open(ctx, id)
		if err != nil {
			return nil, "", err
		}
		if next != nil {
			return next, id, nil
		}
	}
	return nil, "", nil
}

func (w castPlaylistWalk) playable(m *domainlibrary.MediaItem) bool {
	return m != nil && m.File != nil && m.File.Path != "" && w.allowed(m)
}

func (w castPlaylistWalk) children(ctx context.Context, parentID string, kind domainlibrary.MediaItemType, rank func(*domainlibrary.MediaItem) int) ([]*domainlibrary.MediaItem, error) {
	t := string(kind)
	items, err := w.library.ListMediaItems(ctx, domainlibrary.ListMediaItemsFilter{ParentID: &parentID, Type: &t, Limit: castChildrenLimit})
	if err != nil {
		return nil, err
	}
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b *domainlibrary.MediaItem) int { return cmp.Compare(rank(a), rank(b)) })
	return items, nil
}

const castUnnumbered = int(^uint(0) >> 1)

func castEpisodeRank(m *domainlibrary.MediaItem) int {
	if m.IndexNumber == nil {
		return castUnnumbered
	}
	return *m.IndexNumber
}

// Season 0 is the specials: after the numbered seasons.
func castSeasonRank(m *domainlibrary.MediaItem) int {
	if m.IndexNumber == nil || *m.IndexNumber == 0 {
		return castUnnumbered
	}
	return *m.IndexNumber
}

func (w castPlaylistWalk) episodes(ctx context.Context, seasonID string) ([]*domainlibrary.MediaItem, error) {
	return w.children(ctx, seasonID, domainlibrary.Episode, castEpisodeRank)
}

// seasons lists the season ids an entry stands for, in playing order.
func (w castPlaylistWalk) seasons(ctx context.Context, entry *domainlibrary.MediaItem) ([]string, error) {
	switch entry.Type {
	case domainlibrary.Season:
		return []string{string(entry.ID)}, nil
	case domainlibrary.Series:
		items, err := w.children(ctx, string(entry.ID), domainlibrary.Season, castSeasonRank)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(items))
		for _, s := range items {
			ids = append(ids, string(s.ID))
		}
		return ids, nil
	default:
		return nil, nil
	}
}

func (w castPlaylistWalk) entry(ctx context.Context, id string) (*domainlibrary.MediaItem, error) {
	m, err := w.library.GetMediaItem(ctx, id)
	if errors.Is(err, shared.ErrNotFound) {
		return nil, nil
	}
	return m, err
}

func (w castPlaylistWalk) firstOf(ctx context.Context, seasons []string) (*domainlibrary.MediaItem, error) {
	for _, s := range seasons {
		eps, err := w.episodes(ctx, s)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(eps, w.playable); i >= 0 {
			return eps[i], nil
		}
	}
	return nil, nil
}

// after is the episode that follows current inside its entry, nil at its end.
func (w castPlaylistWalk) after(ctx context.Context, entryID string, current *domainlibrary.MediaItem) (*domainlibrary.MediaItem, error) {
	entry, err := w.entry(ctx, entryID)
	if err != nil || entry == nil {
		return nil, err
	}
	seasons, err := w.seasons(ctx, entry)
	if err != nil {
		return nil, err
	}
	season := slices.Index(seasons, current.ParentID)
	if season < 0 {
		return nil, nil
	}
	eps, err := w.episodes(ctx, current.ParentID)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(eps, func(m *domainlibrary.MediaItem) bool { return m.ID == current.ID })
	if at >= 0 {
		if i := slices.IndexFunc(eps[at+1:], w.playable); i >= 0 {
			return eps[at+1+i], nil
		}
	}
	return w.firstOf(ctx, seasons[season+1:])
}

// open is what an entry starts on: the title itself, or where this profile is
// in the series.
func (w castPlaylistWalk) open(ctx context.Context, id string) (*domainlibrary.MediaItem, error) {
	entry, err := w.entry(ctx, id)
	if err != nil || entry == nil {
		return nil, err
	}
	switch entry.Type {
	case domainlibrary.MovieItem, domainlibrary.Episode:
		if w.playable(entry) {
			return entry, nil
		}
		return nil, nil
	case domainlibrary.Season:
		eps, err := w.episodes(ctx, id)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(eps, func(m *domainlibrary.MediaItem) bool { return w.playable(m) && !w.watched(ctx, m) }); i >= 0 {
			return eps[i], nil
		}
		return w.firstOf(ctx, []string{id})
	case domainlibrary.Series:
		if w.target != nil {
			target, _, ok, err := w.target.GetSeriesPlayTarget(ctx, w.profileID, entry.ID)
			if err != nil {
				return nil, err
			}
			if ok {
				ep, err := w.entry(ctx, string(target.MediaItemID))
				if err != nil {
					return nil, err
				}
				if w.playable(ep) {
					return ep, nil
				}
			}
		}
		seasons, err := w.seasons(ctx, entry)
		if err != nil {
			return nil, err
		}
		return w.firstOf(ctx, seasons)
	default:
		return nil, nil
	}
}

func (w castPlaylistWalk) watched(ctx context.Context, m *domainlibrary.MediaItem) bool {
	if w.resume == nil {
		return false
	}
	wp, err := w.resume.GetWatchProgress(ctx, string(w.profileID), string(m.ID))
	return err == nil && wp != nil && wp.Completed
}
