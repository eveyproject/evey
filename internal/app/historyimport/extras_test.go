package historyimport

import (
	"context"
	"encoding/base64"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// fakeExtras is the Evey side of the opt-in categories.
type fakeExtras struct {
	mu        sync.Mutex
	libs      []Library
	favs      map[StateKey]bool
	ratings   map[StateKey]int
	profiles  map[shared.ProfileID]ProfileState
	access    map[shared.UserID]LibraryAccess
	playlists map[shared.ProfileID][]PlaylistState
	locked    []string
	// beforeLock runs when the apply locks: another writer getting there
	// first.
	beforeLock func()
	nextID     int
}

func newFakeExtras() *fakeExtras {
	return &fakeExtras{
		favs: map[StateKey]bool{}, ratings: map[StateKey]int{},
		profiles:  map[shared.ProfileID]ProfileState{"p1": {}, "p2": {}},
		access:    map[shared.UserID]LibraryAccess{"u1": {}, "u2": {}},
		playlists: map[shared.ProfileID][]PlaylistState{},
	}
}

func (f *fakeExtras) lock(what string, forUpdate bool) {
	if !forUpdate {
		return
	}
	if f.beforeLock != nil {
		f.beforeLock()
		f.beforeLock = nil
	}
	f.mu.Lock()
	f.locked = append(f.locked, what)
	f.mu.Unlock()
}

func (f *fakeExtras) Libraries(context.Context) ([]Library, error) { return f.libs, nil }

func (f *fakeExtras) ReadMarks(_ context.Context, keys []StateKey) (map[StateKey]bool, map[StateKey]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	favs, ratings := map[StateKey]bool{}, map[StateKey]int{}
	for _, k := range keys {
		if f.favs[k] {
			favs[k] = true
		}
		if v := f.ratings[k]; v != 0 {
			ratings[k] = v
		}
	}
	return favs, ratings, nil
}

func (f *fakeExtras) ReadProfile(_ context.Context, id shared.ProfileID, forUpdate bool) (ProfileState, error) {
	f.lock("profile "+string(id), forUpdate)
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[id]
	if !ok {
		return ProfileState{}, shared.ErrNotFound
	}
	return p, nil
}

func (f *fakeExtras) ReadLibraryAccess(_ context.Context, id shared.UserID, forUpdate bool) (LibraryAccess, error) {
	f.lock("user "+string(id), forUpdate)
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.access[id]
	if !ok {
		return LibraryAccess{}, shared.ErrNotFound
	}
	return a, nil
}

func (f *fakeExtras) ListPlaylists(_ context.Context, id shared.ProfileID, forUpdate bool) ([]PlaylistState, error) {
	f.lock("playlists "+string(id), forUpdate)
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []PlaylistState
	for _, p := range f.playlists[id] {
		p.Items = slices.Clone(p.Items)
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeExtras) AddFavorites(_ context.Context, keys []StateKey) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		f.favs[k] = true
	}
	return nil
}

func (f *fakeExtras) AddRatings(_ context.Context, rows []RatingRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range rows {
		if f.ratings[r.Key] == 0 {
			f.ratings[r.Key] = r.Value
		}
	}
	return nil
}

func (f *fakeExtras) CreatePlaylist(_ context.Context, id shared.ProfileID, name string, items []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.playlists[id] = append(f.playlists[id], PlaylistState{ID: "pl-new" + string(rune('0'+f.nextID)), Name: name, Manual: true, Items: slices.Clone(items)})
	return nil
}

func (f *fakeExtras) AppendPlaylistItems(_ context.Context, playlistID string, items []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for prof, list := range f.playlists {
		for i := range list {
			if list[i].ID == playlistID {
				f.playlists[prof][i].Items = append(f.playlists[prof][i].Items, items...)
			}
		}
	}
	return nil
}

func (f *fakeExtras) WriteParental(_ context.Context, id shared.ProfileID, maxAge *int, tags []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.profiles[id]
	p.ParentalEnabled, p.MaxAge, p.Tags = true, maxAge, tags
	f.profiles[id] = p
	return nil
}

func (f *fakeExtras) WriteAvatarPath(_ context.Context, id shared.ProfileID, avatarPath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.profiles[id]
	p.AvatarPath = avatarPath
	f.profiles[id] = p
	return nil
}

func (f *fakeExtras) WriteLibraryAccess(_ context.Context, id shared.UserID, all bool, ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access[id] = LibraryAccess{Restricted: !all, IDs: slices.Clone(ids)}
	return nil
}

func (f *fakeExtras) profile(id shared.ProfileID) ProfileState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.profiles[id]
}

type fakeAvatars struct {
	mu      sync.Mutex
	saved   map[string][]byte
	removed []string
	n       int
}

func (f *fakeAvatars) Save(id shared.ProfileID, data []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	p := "avatars/" + string(id) + "-" + string(rune('0'+f.n)) + ".png"
	if f.saved == nil {
		f.saved = map[string][]byte{}
	}
	f.saved[p] = data
	return p, nil
}

func (f *fakeAvatars) Remove(p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, p)
}

// withExtras gives the harness the opt-in categories.
func (h *harness) withExtras() (*fakeExtras, *fakeAvatars) {
	x, av := newFakeExtras(), &fakeAvatars{}
	h.svc.extras, h.svc.avatars = x, av
	return x, av
}

// previewWith is preview with playlists sent alongside the records.
func (h *harness) previewWith(t *testing.T, entries []MappingEntry, records []Record, playlists []Playlist) *Preview {
	t.Helper()
	ctx := context.Background()
	_, err := h.svc.SetMapping(ctx, testPlugin, testSource, entries)
	require.NoError(t, err)
	h.asker.fn = func(ctx context.Context, pluginID, _ string, payload map[string]any) (map[string]any, bool, error) {
		var recs []Record
		var pls []Playlist
		for _, r := range records {
			if r.SourceUserID == payload["source_user_id"] {
				recs = append(recs, r)
			}
		}
		for _, p := range playlists {
			if p.SourceUserID == payload["source_user_id"] {
				pls = append(pls, p)
			}
		}
		if _, ingErr := h.svc.IngestBatch(ctx, pluginID, testSource, recs, pls); ingErr != nil {
			return nil, false, ingErr
		}
		return map[string]any{"sent": float64(len(recs))}, true, nil
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.NoError(t, err)
	st := waitPhase(t, h.svc)
	require.Equal(t, PhasePreviewReady, st.Phase, "errors: %v", st.Errors)
	pv, err := h.svc.GetPreview(ctx, testPlugin, testSource)
	require.NoError(t, err)
	require.NotNil(t, pv)
	return pv
}

func markRec(who MappingEntry, tmdb string, fav bool, rating int) Record {
	return Record{SourceUserID: who.SourceUserID, Kind: KindMovie, IDs: map[string]string{"tmdb": tmdb}, Favorite: fav, Rating: rating}
}

// --- counters ---

func TestTally_LastPlayedAndPlayCountsCountWhatTheyName(t *testing.T) {
	t0 := testNow.Add(-48 * time.Hour)
	t1 := testNow.Add(-time.Hour)
	watched := WatchState{Exists: true, Completed: true, PlayCount: 2, LastPlayedAt: t0}

	imp := WatchState{Completed: true, PlayCount: 2, LastPlayedAt: t1}
	final, write := Resolve(watched, imp)
	tl, change := tally(watched, imp, final, write)
	assert.Equal(t, ChangeLastPlayed, change, "only the date moved")
	assert.Equal(t, Tally{AlreadyWatched: 1, LastPlayedUpdated: 1, Changes: 1}, tl)

	imp.PlayCount = 5
	final, write = Resolve(watched, imp)
	tl, change = tally(watched, imp, final, write)
	assert.Equal(t, ChangePlayCount, change)
	assert.Equal(t, Tally{AlreadyWatched: 1, PlayCountsRaised: 1, Changes: 1}, tl, "a title already watched whose count goes up")

	imp = WatchState{Completed: true, PlayCount: 4, LastPlayedAt: t1}
	final, write = Resolve(WatchState{}, imp)
	tl, change = tally(WatchState{}, imp, final, write)
	assert.Equal(t, ChangeWatched, change)
	assert.Equal(t, Tally{NewlyWatched: 1, Changes: 1}, tl, "a newly watched title is counted as that alone")
}

func TestPreview_DivergentIDsCountTheListedItems(t *testing.T) {
	h := newHarness(t)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-a", RelativePath: "A/a.mkv", Size: 1, IDs: map[string]string{"tmdb": "2"}},
		{MediaItemID: "m-b", RelativePath: "A/b.mkv", Size: 1, IDs: map[string]string{"tmdb": "3"}},
	}
	r := fileRec(KindMovie, SourceFile{RelativePath: "A/a.mkv"}, SourceFile{RelativePath: "A/b.mkv"})
	r.IDs = map[string]string{"tmdb": "1"}
	pv := h.preview(t, []MappingEntry{alice}, r)
	u := pv.Users[0]
	assert.Equal(t, 1, u.Matched)
	assert.Equal(t, 2, u.DivergentIDs, "one record, two Evey items listed")
	assert.Len(t, u.DivergentItems, u.DivergentIDs)
}

// --- favorites and ratings ---

func TestIngest_AFavoriteOrALikeAloneIsNotIgnored(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	h.movieAt("11", "m2")
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{markRec(alice, "10", true, 0), markRec(alice, "11", false, 7)})
	require.NoError(t, err)
	assert.Equal(t, Counts{Received: 2, Imported: 2}, c)
	assert.Empty(t, h.staged(), "no watch state from an unplayed record")
	h.svc.mu.Lock()
	acc := h.svc.runs[testPlugin].users[alice.SourceUserID]
	h.svc.mu.Unlock()
	assert.Equal(t, mark{favorite: true}, acc.marks[StateKey{ProfileID: "p1", MediaItemID: "m1"}])
	assert.Equal(t, mark{rating: 1}, acc.marks[StateKey{ProfileID: "p1", MediaItemID: "m2"}], "a rating is folded to its sign")
}

func TestApply_FavoritesAddOnlyAndRatingsOnlyWhereNone(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	for _, n := range []string{"1", "2", "3", "4"} {
		h.movieAt("10"+n, "m"+n)
	}
	k := func(item string) StateKey { return StateKey{ProfileID: "p1", MediaItemID: item} }
	x.favs[k("m2")] = true
	x.ratings[k("m3")] = -1
	x.ratings[k("m4")] = 1
	pv := h.preview(t, []MappingEntry{alice},
		markRec(alice, "101", true, 1), markRec(alice, "102", true, 0),
		markRec(alice, "103", false, 1), markRec(alice, "104", false, 1),
	)
	e := pv.Users[0].Extras
	assert.Equal(t, [2]int{1, 1}, [2]int{e.FavoritesNew, e.FavoritesPresent})
	assert.Equal(t, [3]int{1, 1, 1}, [3]int{e.RatingsNew, e.RatingsPresent, e.RatingsKept})
	assert.Zero(t, pv.Tally.Changes, "marks are not watch states")

	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Favorites: true, Ratings: true}}, "admin")
	require.NoError(t, err)
	assert.True(t, x.favs[k("m1")])
	assert.True(t, x.favs[k("m2")], "never removed")
	assert.Equal(t, 1, x.ratings[k("m1")])
	assert.Equal(t, -1, x.ratings[k("m3")], "a different opinion in Evey is kept")
	assert.Zero(t, h.states.writes, "no watch state written")
}

func TestApply_ChoicesAreCheckedAgainstThePreview(t *testing.T) {
	h := newHarness(t)
	h.withExtras()
	h.movieAt("101", "m1")
	pv := h.preview(t, []MappingEntry{alice, bob}, markRec(alice, "101", true, 0), markRec(bob, "101", true, 0))
	ctx := context.Background()
	cases := []struct {
		name      string
		excluded  []string
		choice    UserChoice
		wantCateg string
	}{
		{"an excluded user", []string{bob.SourceUserID}, UserChoice{SourceUserID: bob.SourceUserID, Favorites: true}, CategoryFavorites},
		{"an unknown user", nil, UserChoice{SourceUserID: "src-nobody", Favorites: true}, CategoryFavorites},
		{"nothing to do", nil, UserChoice{SourceUserID: alice.SourceUserID, Ratings: true}, CategoryRatings},
		{"no picture", nil, UserChoice{SourceUserID: alice.SourceUserID, Avatar: true}, CategoryAvatar},
		{"no parental limit", nil, UserChoice{SourceUserID: alice.SourceUserID, Parental: true}, CategoryParental},
		{"no library access", nil, UserChoice{SourceUserID: alice.SourceUserID, LibraryAccess: true}, CategoryLibraryAccess},
		{"no playlist", nil, UserChoice{SourceUserID: alice.SourceUserID, Playlists: true}, CategoryPlaylists},
	}
	for _, tc := range cases {
		_, err := h.svc.ApplyChoices(ctx, testPlugin, testSource, pv.ID, tc.excluded, nil, []UserChoice{tc.choice}, "admin")
		var ce *ChoiceError
		require.ErrorAs(t, err, &ce, tc.name)
		assert.Equal(t, tc.wantCateg, ce.Category, tc.name)
	}
	_, err := h.svc.ApplyChoices(ctx, testPlugin, testSource, pv.ID, nil, nil, []UserChoice{{SourceUserID: bob.SourceUserID}}, "admin")
	require.NoError(t, err, "a choice of nothing is no choice")
}

// --- playlists ---

func TestApply_PlaylistsCreatedOrCompletedByNameInOrder(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	for _, n := range []string{"1", "2", "3", "4"} {
		h.movieAt("10"+n, "m"+n)
	}
	x.playlists["p1"] = []PlaylistState{
		{ID: "pl-old", Name: "Sunday", Manual: true, Items: []string{"m2"}},
		{ID: "pl-smart", Name: "Recent", Manual: false},
	}
	item := func(tmdb string) Record {
		return Record{Kind: KindMovie, IDs: map[string]string{"tmdb": tmdb}}
	}
	pls := []Playlist{
		{SourceUserID: alice.SourceUserID, ID: "a", Name: " Night ", Items: []Record{item("103"), item("999"), item("101")}},
		{SourceUserID: alice.SourceUserID, ID: "b", Name: "sunday", Items: []Record{item("102"), item("104"), item("101")}},
		{SourceUserID: alice.SourceUserID, ID: "c", Name: "Recent", Items: []Record{item("101")}},
		{SourceUserID: bob.SourceUserID, ID: "d", Name: "Not mapped", Items: []Record{item("101")}},
	}
	pv := h.previewWith(t, []MappingEntry{alice}, nil, pls)
	got := pv.Users[0].Extras.Playlists
	assert.Equal(t, []PreviewPlaylist{
		{Name: "Night", ItemsTotal: 3, ItemsMatched: 2, ItemsNew: 2},
		{Name: "sunday", Exists: true, ItemsTotal: 3, ItemsMatched: 3, ItemsNew: 2},
		{Name: "Recent", Exists: true, ItemsTotal: 1, ItemsMatched: 1},
	}, got, "a smart playlist of that name is left alone")

	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Playlists: true}}, "admin")
	require.NoError(t, err)
	lists, _ := x.ListPlaylists(context.Background(), "p1", false)
	byName := map[string][]string{}
	for _, p := range lists {
		byName[p.Name] = p.Items
	}
	assert.Equal(t, []string{"m3", "m1"}, byName["Night"], "created in the source's order")
	assert.Equal(t, []string{"m2", "m4", "m1"}, byName["Sunday"], "completed, the missing items appended in order")
	assert.Empty(t, byName["Recent"])
	assert.Contains(t, x.locked, "playlists p1")
}

func TestApply_APlaylistCreatedMeanwhileRefusesEverything(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	h.movieAt("101", "m1")
	pv := h.previewWith(t, []MappingEntry{alice}, []Record{movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour))},
		[]Playlist{{SourceUserID: alice.SourceUserID, ID: "a", Name: "Night", Items: []Record{{Kind: KindMovie, IDs: map[string]string{"tmdb": "101"}}}}})
	x.playlists["p1"] = []PlaylistState{{ID: "pl-x", Name: "Night", Manual: true}}
	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Playlists: true}}, "admin")
	require.ErrorIs(t, err, ErrPreviewStale)
	assert.Zero(t, h.states.writes, "nothing written")
}

// --- picture, parental, library access ---

func TestApply_PictureStoredAndTheOldOneRemoved(t *testing.T) {
	h := newHarness(t)
	x, av := h.withExtras()
	x.profiles["p1"] = ProfileState{AvatarPath: "avatars/p1.jpg"}
	h.asker.users = []plugin.HistoryUser{{ID: alice.SourceUserID, Name: "Alice", AvatarBase64: base64.StdEncoding.EncodeToString(pngBytes)}}
	pv := h.preview(t, []MappingEntry{alice})
	e := pv.Users[0].Extras
	assert.True(t, e.AvatarAvailable)
	assert.True(t, e.ProfileHasAvatar)

	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Avatar: true}}, "admin")
	require.NoError(t, err)
	p := x.profile("p1").AvatarPath
	assert.Equal(t, pngBytes, av.saved[p])
	assert.Equal(t, []string{"avatars/p1.jpg"}, av.removed, "the replaced picture goes once committed")
	assert.Contains(t, x.locked, "profile p1")
}

func TestApply_AProfileChangedMeanwhileRefusesAndDropsTheNewPicture(t *testing.T) {
	h := newHarness(t)
	x, av := h.withExtras()
	h.asker.users = []plugin.HistoryUser{{ID: alice.SourceUserID, AvatarBase64: base64.StdEncoding.EncodeToString(pngBytes),
		HasParentalLimit: true, ParentalMaxAge: 12}}
	pv := h.preview(t, []MappingEntry{alice})
	x.beforeLock = func() {
		x.mu.Lock()
		x.profiles["p1"] = ProfileState{AvatarPath: "avatars/p1.png"}
		x.mu.Unlock()
	}
	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Avatar: true, Parental: true}}, "admin")
	require.ErrorIs(t, err, ErrPreviewStale)
	assert.Empty(t, av.saved, "checked before anything is stored")
	assert.Equal(t, "avatars/p1.png", x.profile("p1").AvatarPath)
}

func TestPreviewAndApply_ParentalLimitsKeepThePINAndTheKidsFlag(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	x.profiles["p1"] = ProfileState{HasPIN: true}
	x.profiles["p2"] = ProfileState{}
	h.asker.users = []plugin.HistoryUser{
		{ID: alice.SourceUserID, HasParentalLimit: true, ParentalMaxAge: 12, BlockedTags: []string{" Horror ", "horror", ""}},
		{ID: bob.SourceUserID, BlockedTags: []string{"gore"}},
	}
	pv := h.preview(t, []MappingEntry{alice, bob})
	a, b := pv.Users[0].Extras, pv.Users[1].Extras
	assert.Equal(t, Parental{HasLimit: true, MaxAge: 12, Tags: []string{"Horror"}}, a.SourceParental, "tags trimmed, each once")
	assert.True(t, a.ParentalChange)
	assert.True(t, a.ProfileParentalEffective, "with its PIN the limit takes effect")
	assert.True(t, b.ParentalChange)
	assert.False(t, b.ProfileParentalEffective, "without a PIN or a kids flag it stays without effect")

	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Parental: true}, {SourceUserID: bob.SourceUserID, Parental: true}}, "admin")
	require.NoError(t, err)
	age := 12
	assert.Equal(t, ProfileState{HasPIN: true, ParentalEnabled: true, MaxAge: &age, Tags: []string{"Horror"}}, x.profile("p1"))
	assert.Equal(t, ProfileState{ParentalEnabled: true, Tags: []string{"gore"}}, x.profile("p2"))

	again := h.preview(t, []MappingEntry{alice, bob})
	assert.False(t, again.Users[0].Extras.ParentalChange, "the same limits twice change nothing")
}

func TestSourceLibraries_ResolvedByNameThenByFolder(t *testing.T) {
	libs := []Library{
		{ID: "lib-films", Name: "Films", Paths: []string{"/data/films"}},
		{ID: "lib-tv", Name: "Séries", Paths: []string{"/mnt/media/TV Shows/"}},
	}
	l := SourceLibraries{Known: true, source: []sourceLibrary{
		{name: " films "},
		{name: "Shows", paths: []string{`D:\Media\tv shows`}},
		{name: "Music", paths: []string{"/music"}},
	}}
	resolveSourceLibraries(&l, libs)
	assert.Equal(t, []string{"lib-films", "lib-tv"}, l.IDs)
	assert.Equal(t, []string{"Films", "Séries"}, l.Names)
	assert.Equal(t, []string{"Music"}, l.Unresolved)
}

func TestListSourceUsers_ResolvesLibrariesAndAnOlderPluginSaysNothing(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	x.libs = []Library{{ID: "lib-films", Name: "Films"}}
	h.asker.users = []plugin.HistoryUser{
		{ID: "a", Libraries: []plugin.SourceLibrary{{Name: "Films"}, {Name: "Kids"}}},
		{ID: "b", AllLibraries: true},
		{ID: "c"},
	}
	users, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	require.Len(t, users, 3)
	assert.Equal(t, []string{"Films"}, users[0].Libraries.Names)
	assert.Equal(t, []string{"Kids"}, users[0].Libraries.Unresolved)
	assert.True(t, users[1].Libraries.All)
	assert.False(t, users[2].Libraries.Known, "neither all nor a list: unknown, never no library")
}

func TestApply_LibraryAccessPerEveyUser(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	x.libs = []Library{{ID: "lib-films", Name: "Films"}, {ID: "lib-tv", Name: "TV"}}
	x.access["u1"] = LibraryAccess{}
	x.access["u2"] = LibraryAccess{Restricted: true, IDs: []string{"lib-tv"}}
	h.asker.users = []plugin.HistoryUser{
		{ID: alice.SourceUserID, Libraries: []plugin.SourceLibrary{{Name: "Films"}}},
		{ID: bob.SourceUserID, AllLibraries: true},
	}
	pv := h.preview(t, []MappingEntry{alice, bob})
	a, b := pv.Users[0].Extras, pv.Users[1].Extras
	assert.True(t, a.LibraryAccessChange)
	assert.True(t, a.UserAllLibraries)
	assert.Equal(t, []string{"Films"}, a.SourceLibraries.Names)
	assert.True(t, b.LibraryAccessChange)
	assert.Equal(t, []string{"TV"}, b.UserLibraries)

	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, LibraryAccess: true}, {SourceUserID: bob.SourceUserID, LibraryAccess: true}}, "admin")
	require.NoError(t, err)
	assert.Equal(t, LibraryAccess{Restricted: true, IDs: []string{"lib-films"}}, x.access["u1"])
	assert.Equal(t, LibraryAccess{Restricted: false}, x.access["u2"], "all libraries lifts the restriction")
	assert.Contains(t, x.locked, "user u1")
}

func TestPreview_TwoSourceUsersOnOneEveyUserWithOtherLibrariesAreNotOffered(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	x.libs = []Library{{ID: "lib-films", Name: "Films"}, {ID: "lib-tv", Name: "TV"}}
	x.profiles["p1b"] = ProfileState{}
	h.svc.profiles = &fakeProfiles{m: map[shared.ProfileID]shared.UserID{"p1": "u1", "p1b": "u1", "p2": "u2"}}
	second := MappingEntry{SourceUserID: "src-second", SourceUserName: "Second", UserID: "u1", ProfileID: "p1b"}
	h.asker.users = []plugin.HistoryUser{
		{ID: alice.SourceUserID, Libraries: []plugin.SourceLibrary{{Name: "Films"}}},
		{ID: second.SourceUserID, Libraries: []plugin.SourceLibrary{{Name: "TV"}}},
	}
	pv := h.preview(t, []MappingEntry{alice, second})
	for _, u := range pv.Users {
		assert.False(t, u.Extras.LibraryAccessChange, u.Entry.SourceUserID)
	}
	require.NotEmpty(t, pv.Errors)
	assert.Contains(t, pv.Errors[len(pv.Errors)-1], "library access")
	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, LibraryAccess: true}}, "admin")
	var ce *ChoiceError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, CategoryLibraryAccess, ce.Category)
}
