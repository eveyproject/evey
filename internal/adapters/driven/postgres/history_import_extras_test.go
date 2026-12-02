package postgres_test

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

var extrasPNG = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 32)...)

func movieRef(tmdb string) historyimport.Record {
	return historyimport.Record{Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": tmdb}}
}

func (f *historyFixture) applyChoices(t *testing.T, pv *historyimport.Preview, c historyimport.UserChoice) error {
	t.Helper()
	c.SourceUserID = "src-1"
	_, err := f.svc.ApplyChoices(context.Background(), histPlugin, histSource, pv.ID, nil, nil, []historyimport.UserChoice{c}, "admin")
	return err
}

func (f *historyFixture) strings(t *testing.T, q string, args ...any) []string {
	t.Helper()
	rs, err := f.db.Query(q, args...)
	require.NoError(t, err)
	defer rs.Close()
	var out []string
	for rs.Next() {
		var v string
		require.NoError(t, rs.Scan(&v))
		out = append(out, v)
	}
	require.NoError(t, rs.Err())
	return out
}

func TestHistoryImport_ExtrasWrittenOnlyWhenChosen(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	films := newTestLibrary("hx-films")
	films.Name, films.Paths = "Films", []string{"/media/films"}
	shows := newTestLibrary("hx-shows")
	shows.Name, shows.Paths = "Series", []string{"/media/TV Shows"}
	for _, l := range []*library.Library{films, shows} {
		require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, l))
	}
	for i, tmdb := range []string{"101", "102", "103", "104"} {
		mkItem(t, f.db, films.ID, "m"+tmdb, "", library.MovieItem, "Film "+tmdb, 0, 2000+i, map[string]string{"tmdb": tmdb})
	}
	_, err := f.db.Exec(`INSERT INTO favorites (id, profile_id, media_item_id) VALUES ('fav-x', 'hi-p', 'm102')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO user_ratings (profile_id, media_item_id, value) VALUES ('hi-p', 'm103', -1)`)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE profiles SET parental_pin_hash = 'pin-hash', avatar_path = 'avatars/hi-p.jpg' WHERE id = 'hi-p'`)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(f.dataDir, "avatars"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.dataDir, "avatars", "hi-p.jpg"), []byte("old"), 0o644))
	_, err = f.db.Exec(`INSERT INTO playlists (id, name, profile_id, type) VALUES ('pl-sunday', 'Sunday', 'hi-p', 'manual')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO playlist_items (playlist_id, media_item_id, sort_order) VALUES ('pl-sunday', 'm102', 0)`)
	require.NoError(t, err)

	f.asker.users = []plugin.HistoryUser{{
		ID: "src-1", Name: "Alice", AvatarBase64: base64.StdEncoding.EncodeToString(extrasPNG),
		HasParentalLimit: true, ParentalMaxAge: 12, BlockedTags: []string{"horror"},
		Libraries: []plugin.SourceLibrary{{Name: "films"}, {Name: "Shows", Paths: []string{`D:\tv shows`}}, {Name: "Music"}},
	}}
	recs := []historyimport.Record{
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "101"}, Favorite: true, Rating: 1},
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "102"}, Favorite: true},
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "103"}, Rating: 1},
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "104"}, Favorite: true, Rating: -1},
	}
	f.asker.playlists = []historyimport.Playlist{
		{SourceUserID: "src-1", ID: "a", Name: "Night", Items: []historyimport.Record{movieRef("103"), movieRef("999"), movieRef("101")}},
		{SourceUserID: "src-1", ID: "b", Name: "Sunday", Items: []historyimport.Record{movieRef("104"), movieRef("101")}},
	}

	pv := f.previewOnce(t, recs...)
	require.Len(t, pv.Users, 1)
	x := pv.Users[0].Extras
	assert.Equal(t, [2]int{2, 1}, [2]int{x.FavoritesNew, x.FavoritesPresent})
	assert.Equal(t, [3]int{2, 0, 1}, [3]int{x.RatingsNew, x.RatingsPresent, x.RatingsKept})
	assert.Equal(t, []historyimport.PreviewPlaylist{
		{Name: "Night", ItemsTotal: 3, ItemsMatched: 2, ItemsNew: 2},
		{Name: "Sunday", Exists: true, ItemsTotal: 2, ItemsMatched: 2, ItemsNew: 2},
	}, x.Playlists)
	assert.True(t, x.AvatarAvailable)
	assert.True(t, x.ProfileHasAvatar)
	assert.True(t, x.ParentalChange)
	assert.True(t, x.ProfileParentalEffective, "the profile has a PIN")
	assert.Equal(t, []string{"Films", "Series"}, x.SourceLibraries.Names, "by name, then by the folder's last segment")
	assert.Equal(t, []string{"Music"}, x.SourceLibraries.Unresolved)
	assert.True(t, x.UserAllLibraries)
	assert.True(t, x.LibraryAccessChange)

	// History only: none of the categories is written.
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	assert.Equal(t, []string{"m102"}, f.strings(t, `SELECT media_item_id FROM favorites WHERE profile_id = 'hi-p'`))
	assert.Equal(t, []string{"Sunday"}, f.strings(t, `SELECT name FROM playlists WHERE profile_id = 'hi-p'`))

	// A favorite that appeared meanwhile is skipped, not stale; a playlist
	// that appeared meanwhile is.
	pv = f.previewOnce(t, recs...)
	_, err = f.db.Exec(`INSERT INTO favorites (id, profile_id, media_item_id) VALUES ('fav-y', 'hi-p', 'm101')`)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO playlists (id, name, profile_id, type) VALUES ('pl-night', 'Night', 'hi-p', 'manual')`)
	require.NoError(t, err)
	err = f.applyChoices(t, pv, historyimport.UserChoice{Favorites: true, Playlists: true})
	require.ErrorIs(t, err, historyimport.ErrPreviewStale)
	assert.ElementsMatch(t, []string{"m101", "m102"}, f.strings(t, `SELECT media_item_id FROM favorites WHERE profile_id = 'hi-p'`), "nothing written")
	_, err = f.db.Exec(`DELETE FROM playlists WHERE id = 'pl-night'`)
	require.NoError(t, err)

	_, err = f.db.Exec(`DELETE FROM favorites WHERE id = 'fav-y'`)
	require.NoError(t, err)
	pv = f.previewOnce(t, recs...)
	_, err = f.db.Exec(`INSERT INTO favorites (id, profile_id, media_item_id) VALUES ('fav-z', 'hi-p', 'm104')`)
	require.NoError(t, err)
	_, err = f.svc.ApplyChoices(ctx, histPlugin, histSource, pv.ID, nil, nil, []historyimport.UserChoice{{
		SourceUserID: "src-1", Favorites: true, Ratings: true, Playlists: true, Avatar: true, Parental: true, LibraryAccess: true,
	}}, "admin")
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"m101", "m102", "m104"}, f.strings(t, `SELECT media_item_id FROM favorites WHERE profile_id = 'hi-p'`))
	assert.ElementsMatch(t, []string{"m101=1", "m103=-1", "m104=-1"},
		f.strings(t, `SELECT media_item_id || '=' || value FROM user_ratings WHERE profile_id = 'hi-p'`), "the dislike in Evey is kept")
	night := f.strings(t, `SELECT i.media_item_id FROM playlist_items i JOIN playlists p ON p.id = i.playlist_id
	                         WHERE p.profile_id = 'hi-p' AND p.name = 'Night' ORDER BY i.sort_order`)
	assert.Equal(t, []string{"m103", "m101"}, night)
	assert.Equal(t, []string{"manual"}, f.strings(t, `SELECT type FROM playlists WHERE name = 'Night'`))
	sunday := f.strings(t, `SELECT media_item_id FROM playlist_items WHERE playlist_id = 'pl-sunday' ORDER BY sort_order`)
	assert.Equal(t, []string{"m102", "m104", "m101"}, sunday)

	var avatar, pin string
	var enabled, kids bool
	var age *int64
	var tags []string
	require.NoError(t, f.db.QueryRow(`SELECT avatar_path, parental_pin_hash, parental_enabled, is_kids, parental_max_age, parental_blocked_tags
	                                    FROM profiles WHERE id = 'hi-p'`).Scan(&avatar, &pin, &enabled, &kids, &age, pq.Array(&tags)))
	assert.Equal(t, "pin-hash", pin, "the PIN is never touched")
	assert.False(t, kids)
	assert.True(t, enabled)
	require.NotNil(t, age)
	assert.Equal(t, int64(12), *age)
	assert.Equal(t, []string{"horror"}, tags)
	stored, err := os.ReadFile(filepath.Join(f.dataDir, avatar))
	require.NoError(t, err)
	assert.Equal(t, extrasPNG, stored)
	_, err = os.Stat(filepath.Join(f.dataDir, "avatars", "hi-p.jpg"))
	assert.True(t, os.IsNotExist(err), "the replaced picture is removed")

	var restricted bool
	require.NoError(t, f.db.QueryRow(`SELECT library_restricted FROM users WHERE id = 'hi-u'`).Scan(&restricted))
	assert.True(t, restricted)
	assert.ElementsMatch(t, []string{"hx-films", "hx-shows"}, f.strings(t, `SELECT library_id FROM library_access WHERE user_id = 'hi-u'`))

	// Twice: nothing left to do, and the media metadata never moved.
	again := f.previewOnce(t, recs...)
	ax := again.Users[0].Extras
	assert.Zero(t, ax.FavoritesNew+ax.RatingsNew)
	assert.False(t, ax.ParentalChange || ax.LibraryAccessChange)
	for _, p := range ax.Playlists {
		assert.Zero(t, p.ItemsNew, p.Name)
	}
	assert.Equal(t, []string{"Film 101"}, f.strings(t, `SELECT title FROM media_items WHERE id = 'm101'`))
}

func TestHistoryExtrasRepo_AllLibrariesLiftsTheRestriction(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("hx-lib")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib))
	repo := postgres.NewHistoryExtrasRepository(f.db)
	require.NoError(t, repo.WriteLibraryAccess(ctx, "hi-u", false, []string{"hx-lib", "hx-gone"}))
	acc, err := repo.ReadLibraryAccess(ctx, "hi-u", false)
	require.NoError(t, err)
	assert.Equal(t, historyimport.LibraryAccess{Restricted: true, IDs: []string{"hx-lib"}}, acc, "a library deleted meanwhile is skipped")
	require.NoError(t, repo.WriteLibraryAccess(ctx, "hi-u", true, nil))
	acc, err = repo.ReadLibraryAccess(ctx, "hi-u", false)
	require.NoError(t, err)
	assert.Equal(t, historyimport.LibraryAccess{}, acc)
	_, err = repo.ReadLibraryAccess(ctx, shared.UserID("nobody"), false)
	assert.ErrorIs(t, err, shared.ErrNotFound)
}
