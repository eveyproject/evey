package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplaylist "github.com/eveyproject/evey/internal/app/playlist"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainplayback "github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/playlist"
	"github.com/eveyproject/evey/internal/domain/shared"
)

type castPlaylistFake struct {
	owner string
	rows  []*playlist.PlaylistItem
	err   error
}

func (f *castPlaylistFake) GetItems(_ context.Context, _ string, profileID shared.ProfileID) ([]*domainlibrary.MediaItem, []*playlist.PlaylistItem, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	if string(profileID) != f.owner {
		return nil, nil, appplaylist.ErrNotOwner
	}
	return nil, f.rows, nil
}

type castLibraryFake struct {
	items map[string]*domainlibrary.MediaItem
}

func (f castLibraryFake) GetMediaItem(_ context.Context, id string) (*domainlibrary.MediaItem, error) {
	if m, ok := f.items[id]; ok {
		return m, nil
	}
	return nil, shared.ErrNotFound
}

func (f castLibraryFake) ListMediaItems(_ context.Context, filter domainlibrary.ListMediaItemsFilter) ([]*domainlibrary.MediaItem, error) {
	// Titles, not numbers, order the real answer: any order will do here.
	var out []*domainlibrary.MediaItem
	for _, m := range f.items {
		if m.ParentID == *filter.ParentID && string(m.Type) == *filter.Type {
			out = append(out, m)
		}
	}
	return out, nil
}

type castTargetFake string

func (f castTargetFake) GetSeriesPlayTarget(context.Context, shared.ProfileID, shared.MediaItemID) (domainplayback.SeriesEpisode, bool, bool, error) {
	return domainplayback.SeriesEpisode{MediaItemID: shared.MediaItemID(f)}, true, f != "", nil
}

func castPlaylistLibrary() map[string]*domainlibrary.MediaItem {
	items := map[string]*domainlibrary.MediaItem{}
	add := func(id string, kind domainlibrary.MediaItemType, parent string, index int, file bool) {
		m := &domainlibrary.MediaItem{ID: shared.MediaItemID(id), Type: kind, ParentID: parent, LibraryID: "lib-a", Title: id}
		if index >= 0 {
			m.IndexNumber = &index
		}
		if file {
			m.File = &domainlibrary.MediaFile{Path: "/media/" + id + ".mkv"}
		}
		items[id] = m
	}
	add("film", domainlibrary.MovieItem, "", -1, true)
	add("film2", domainlibrary.MovieItem, "", -1, true)
	add("show", domainlibrary.Series, "", -1, false)
	add("s0", domainlibrary.Season, "show", 0, false)
	add("s1", domainlibrary.Season, "show", 1, false)
	add("s2", domainlibrary.Season, "show", 2, false)
	add("special", domainlibrary.Episode, "s0", 1, true)
	add("s1e1", domainlibrary.Episode, "s1", 1, true)
	add("s1e2", domainlibrary.Episode, "s1", 2, true)
	add("s2e1", domainlibrary.Episode, "s2", 1, true)
	return items
}

type castNextAnswer struct {
	ID    string `json:"next_media_item_id"`
	Entry string `json:"playlist_entry_id"`
	Token string `json:"token"`
}

func castPlaylistHandler(t *testing.T, entries []string, parental ParentalChecker) *hlsVODServe {
	t.Helper()
	items := castPlaylistLibrary()
	h, _ := newCastNextHandler(t, &prewarmStreamsGetter{items: items}, &libIDAccessChecker{allowed: map[string]bool{"lib-a": true}}, parental)
	pl := &castPlaylistFake{owner: "p1"}
	for i, id := range entries {
		kind := playlist.MediaTypeVideo
		if id == "song" {
			kind = playlist.MediaTypeMusic
		}
		pl.rows = append(pl.rows, &playlist.PlaylistItem{MediaItemID: shared.MediaItemID(id), SortOrder: i, MediaType: kind})
	}
	h.castPlaylists = pl
	h.castLibrary = castLibraryFake{items: items}
	return h
}

func askCastNext(t *testing.T, h *hlsVODServe, mediaID, entry string, st *shared.StreamToken) (int, castNextAnswer) {
	t.Helper()
	q := url.Values{"playlist": {"pl-1"}, "entry": {entry}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/"+mediaID+"/cast-next?"+q.Encode(), nil)
	req.SetPathValue("id", mediaID)
	req = req.WithContext(context.WithValue(req.Context(), streamTokenCtxKey, st))
	w := httptest.NewRecorder()
	h.serveCastNext(w, req)
	var a castNextAnswer
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &a))
	}
	return w.Code, a
}

func TestCastNext_Playlist_PlaysThrough(t *testing.T) {
	h := castPlaylistHandler(t, []string{"film", "song", "show", "gone", "film2"}, testFakeParentalChecker{})
	played := []string{"film"}
	media, entry := "film", "film"
	for range 10 {
		code, a := askCastNext(t, h, media, entry, castToken(media))
		if code == http.StatusNoContent {
			break
		}
		require.Equal(t, http.StatusOK, code)
		_, ok := h.streamTokens.Validate(a.Token, a.ID)
		require.True(t, ok, "the receiver needs a live token for the next title")
		media, entry = a.ID, a.Entry
		played = append(played, media)
	}
	assert.Equal(t, []string{"film", "s1e1", "s1e2", "s2e1", "special", "film2"}, played)
}

// The same episode alone and inside its series are two entries: told apart by
// the media id only, the series would start over at the lone episode for ever.
func TestCastNext_Playlist_EntryTellsTheSameEpisodeApart(t *testing.T) {
	h := castPlaylistHandler(t, []string{"s1e2", "show"}, testFakeParentalChecker{})
	_, a := askCastNext(t, h, "s1e2", "s1e2", castToken("s1e2"))
	assert.Equal(t, castNextAnswer{ID: "s1e1", Entry: "show", Token: a.Token}, a)
	_, a = askCastNext(t, h, "s1e2", "show", castToken("s1e2"))
	assert.Equal(t, "s2e1", a.ID)
}

func TestCastNext_Playlist_SeriesStartsWhereTheProfileIs(t *testing.T) {
	h := castPlaylistHandler(t, []string{"film", "show"}, testFakeParentalChecker{})
	h.castSeriesTarget = castTargetFake("s2e1")
	_, a := askCastNext(t, h, "film", "film", castToken("film"))
	assert.Equal(t, "s2e1", a.ID)
}

func TestCastNext_Playlist_SkipsWhatTheProfileMayNotSee(t *testing.T) {
	h := castPlaylistHandler(t, []string{"film", "s1e1", "film2"}, &blockMediaParental{blocked: map[string]bool{"s1e1": true}})
	code, a := askCastNext(t, h, "film", "film", castToken("film"))
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "film2", a.ID)
}

func TestCastNext_Playlist_RefusesWhatIsNotTheTokens(t *testing.T) {
	h := castPlaylistHandler(t, []string{"film", "film2"}, testFakeParentalChecker{})
	other := castToken("film")
	other.ProfileID = "p2"
	code, _ := askCastNext(t, h, "film", "film", other)
	assert.Equal(t, http.StatusNoContent, code, "another profile's playlist does not exist for this token")

	code, _ = askCastNext(t, h, "film", "removed", castToken("film"))
	assert.Equal(t, http.StatusNoContent, code, "the entry left the playlist while it played")

	h.castPlaylists = &castPlaylistFake{err: errors.New("db down")}
	code, _ = askCastNext(t, h, "film", "film", castToken("film"))
	assert.Equal(t, http.StatusInternalServerError, code)
}
