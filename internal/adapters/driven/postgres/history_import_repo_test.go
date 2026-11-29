package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/avatarfile"
)

// exportAsker plays the plugin: asked to export a user, it sends the records
// through Ingest as HostService.ImportWatchHistory would.
type exportAsker struct {
	svc       *historyimport.Service
	records   []historyimport.Record
	playlists []historyimport.Playlist
	users     []plugin.HistoryUser // the answer to history.users
}

func (a *exportAsker) Ask(ctx context.Context, pluginID, event string, payload map[string]any, _ time.Duration) (plugin.Answer, error) {
	if event == historyimport.UsersEvent && a.users != nil {
		return plugin.Answer{Handled: true, HistoryUsers: &plugin.HistoryUsersAnswer{Users: a.users}}, nil
	}
	if event != historyimport.ExportEvent {
		return plugin.Answer{}, nil
	}
	var mine []historyimport.Record
	for _, r := range a.records {
		if r.SourceUserID == payload["source_user_id"] {
			mine = append(mine, r)
		}
	}
	var pls []historyimport.Playlist
	for _, p := range a.playlists {
		if p.SourceUserID == payload["source_user_id"] {
			pls = append(pls, p)
		}
	}
	sourceID, _ := payload["source_id"].(string)
	if _, err := a.svc.IngestBatch(ctx, pluginID, sourceID, mine, pls); err != nil {
		//nolint:nilerr // the plugin protocol carries a failure in the answer, not in the transport error.
		return plugin.Answer{Handled: true, HistoryExport: &plugin.HistoryExportAnswer{Error: err.Error()}}, nil
	}
	return plugin.Answer{Handled: true, HistoryExport: &plugin.HistoryExportAnswer{Sent: len(mine)}}, nil
}

type historyFixture struct {
	db    *sql.DB
	svc   *historyimport.Service
	asker *exportAsker
	wp    *postgres.WatchProgressRepository
	store *postgres.HistoryImportRepository
	// dataDir holds the pictures an apply stores.
	dataDir string
}

const (
	histPlugin = "hi-plugin"
	histSource = "src-hi"
)

func newHistoryFixture(t *testing.T) (*historyFixture, func()) {
	t.Helper()
	db, cleanup := testhelpers.StartPostgres(t)
	ctx := context.Background()
	u := newTestUser("hi-u")
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	require.NoError(t, postgres.NewProfileRepository(db).Create(ctx, newTestProfile("hi-p", u.ID)))
	p := newTestPlugin(histPlugin)
	p.Permissions = []string{historyimport.Permission}
	p.Status = plugin.Running
	require.NoError(t, postgres.NewPluginRepository(db).Create(ctx, p))
	lan := postgres.NewPluginLanDestinationRepository(db)
	require.NoError(t, lan.Upsert(ctx, lanRow(histPlugin, histSource, "Source")))
	f := &historyFixture{
		db:      db,
		asker:   &exportAsker{},
		wp:      postgres.NewWatchProgressRepository(db),
		store:   postgres.NewHistoryImportRepository(db),
		dataDir: t.TempDir(),
	}
	f.svc = historyimport.NewService(ctx, historyimport.Deps{
		Plugins:    postgres.NewPluginRepository(db),
		Runner:     f.asker,
		Users:      postgres.NewUserRepository(db),
		Profiles:   postgres.NewProfileRepository(db),
		Mapping:    f.store,
		Reports:    f.store,
		Sources:    lan,
		Matcher:    postgres.NewHistoryMatchRepository(db),
		States:     postgres.NewHistoryStateRepository(db),
		UnitOfWork: postgres.NewTxUnit(db),
		Languages:  postgres.NewHistoryLanguageRepository(db),
		Extras:     postgres.NewHistoryExtrasRepository(db),
		Avatars:    avatarfile.Store{DataDir: f.dataDir},
	})
	f.asker.svc = f.svc
	_, err := f.svc.SetMapping(ctx, histPlugin, histSource, []historyimport.MappingEntry{
		{SourceUserID: "src-1", SourceUserName: "Alice", UserID: u.ID, ProfileID: "hi-p"},
	})
	require.NoError(t, err)
	return f, cleanup
}

// previewOnce runs a preview of the records and returns it.
func (f *historyFixture) previewOnce(t *testing.T, records ...historyimport.Record) *historyimport.Preview {
	t.Helper()
	ctx := context.Background()
	f.asker.records = records
	_, err := f.svc.StartPreview(ctx, histPlugin, histSource, "admin")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		st, stErr := f.svc.Status(ctx, histPlugin, histSource)
		require.NoError(t, stErr)
		return st.Phase != historyimport.PhasePreviewing
	}, 20*time.Second, 10*time.Millisecond, "the preview did not finish")
	pv, err := f.svc.GetPreview(ctx, histPlugin, histSource)
	require.NoError(t, err)
	require.NotNil(t, pv)
	require.Empty(t, pv.Errors)
	return pv
}

// importOnce previews the records, applies the preview and returns the report.
func (f *historyFixture) importOnce(t *testing.T, records ...historyimport.Record) historyimport.Report {
	t.Helper()
	pv := f.previewOnce(t, records...)
	_, err := f.svc.Apply(context.Background(), histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	rep, err := f.store.GetReport(context.Background(), histPlugin, histSource)
	require.NoError(t, err)
	require.NotNil(t, rep)
	require.Empty(t, rep.Errors)
	return *rep
}

type wpRow struct {
	Position   int64
	Completed  bool
	PlayCount  int
	LastPlayed time.Time
}

func (f *historyFixture) rows(t *testing.T) map[string]wpRow {
	t.Helper()
	rs, err := f.db.Query(`SELECT media_item_id, position_ms, completed, play_count, last_played_at FROM watch_progress WHERE profile_id = 'hi-p'`)
	require.NoError(t, err)
	defer rs.Close()
	out := map[string]wpRow{}
	for rs.Next() {
		var id string
		var r wpRow
		require.NoError(t, rs.Scan(&id, &r.Position, &r.Completed, &r.PlayCount, &r.LastPlayed))
		r.LastPlayed = r.LastPlayed.UTC()
		out[id] = r
	}
	require.NoError(t, rs.Err())
	return out
}

// mkItem creates an item; ids nil means an item enrichment never touched.
func mkItem(t *testing.T, db *sql.DB, lib shared.LibraryID, id, parent string, typ library.MediaItemType, title string, index int, year int, ids map[string]string) {
	t.Helper()
	it := newTestMediaItem(id, lib)
	it.Type = typ
	it.ParentID = parent
	it.Title = title
	it.SortTitle = title
	if index > 0 || typ == library.Season {
		n := index
		it.IndexNumber = &n
	}
	it.Catalog = nil
	if ids != nil || year > 0 {
		it.Catalog = &library.MediaCatalog{ProviderIDs: ids, Genres: []string{}, Studios: []string{}, Tags: []string{}}
		if ids == nil {
			it.Catalog.ProviderIDs = map[string]string{}
		}
		if year > 0 {
			y := year
			it.Catalog.Year = &y
		}
	}
	require.NoError(t, postgres.NewMediaItemRepository(db).Create(context.Background(), it))
}

func TestHistoryImport_MatchingAgainstTheLibraries(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib1, lib2 := newTestLibrary("hi-lib1"), newTestLibrary("hi-lib2")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib1))
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib2))
	db := f.db

	mkItem(t, db, lib1.ID, "m-matrix", "", library.MovieItem, "The Matrix", 0, 1999, map[string]string{"tmdb": "603", "imdb": "tt0133093"})
	mkItem(t, db, lib2.ID, "m-matrix-4k", "", library.MovieItem, "The Matrix", 0, 1999, map[string]string{"tmdb": "603"})
	mkItem(t, db, lib1.ID, "m-pulp", "", library.MovieItem, "Pulp Fiction", 0, 1994, map[string]string{"imdb": "tt0110912"})
	mkItem(t, db, lib1.ID, "m-amelie", "", library.MovieItem, "Le Fabuleux Destin d'Amélie Poulain", 0, 2001, nil)
	mkItem(t, db, lib1.ID, "m-amelie-remake", "", library.MovieItem, "Le Fabuleux Destin d'Amelie Poulain", 0, 2031, nil)
	mkItem(t, db, lib1.ID, "m-tvdb", "", library.MovieItem, "A Film Known By TVDB", 0, 2010, map[string]string{"thetvdb": "4242"})
	// A series known by its ids, with a season and its episodes.
	mkItem(t, db, lib1.ID, "s-got", "", library.Series, "Game of Thrones", 0, 2011, map[string]string{"thetvdb": "121361"})
	mkItem(t, db, lib1.ID, "s-got-1", "s-got", library.Season, "Season 1", 1, 0, nil)
	mkItem(t, db, lib1.ID, "e-got-101", "s-got-1", library.Episode, "Winter Is Coming", 1, 0, nil)
	mkItem(t, db, lib1.ID, "e-got-102", "s-got-1", library.Episode, "The Kingsroad", 2, 0, nil)
	mkItem(t, db, lib1.ID, "e-got-103", "s-got-1", library.Episode, "Lord Snow", 3, 0, nil)
	// A series without ids, found by its title; one without season rows.
	mkItem(t, db, lib1.ID, "s-dark", "", library.Series, "Dark", 0, 2017, nil)
	mkItem(t, db, lib1.ID, "s-dark-0", "s-dark", library.Season, "Specials", 0, 0, nil)
	mkItem(t, db, lib1.ID, "e-dark-001", "s-dark-0", library.Episode, "Special", 1, 0, nil)
	mkItem(t, db, lib1.ID, "s-flat", "", library.Series, "Flat Show", 0, 2020, nil)
	mkItem(t, db, lib1.ID, "e-flat-3", "s-flat", library.Episode, "Third", 3, 0, nil)
	// An episode whose show the import cannot find, known by its own ids.
	mkItem(t, db, lib1.ID, "s-odd", "", library.Series, "Renamed Locally", 0, 2015, nil)
	mkItem(t, db, lib1.ID, "s-odd-2", "s-odd", library.Season, "Season 2", 2, 0, nil)
	mkItem(t, db, lib1.ID, "e-odd-205", "s-odd-2", library.Episode, "Five", 5, 0, map[string]string{"tmdb": "777005"})
	// A series metadata renamed: the other server still knows its folder name.
	mkItem(t, db, lib1.ID, "s-bulk", "", library.Series, "Bulk: The Series", 0, 2011, nil)
	mkItem(t, db, lib1.ID, "s-bulk-1", "s-bulk", library.Season, "Season 1", 1, 0, nil)
	mkItem(t, db, lib1.ID, "e-bulk-102", "s-bulk-1", library.Episode, "Two", 2, 0, nil)
	_, err := db.ExecContext(ctx, `UPDATE media_items SET scan_title = 'Bulk Show' WHERE id = 's-bulk'`)
	require.NoError(t, err)

	ep := func(show map[string]string, title string, year, season, episode int, own map[string]string) historyimport.Record {
		return historyimport.Record{SourceUserID: "src-1", Kind: historyimport.KindEpisode, ShowIDs: show, IDs: own,
			Title: title, Year: year, Season: season, Episode: episode, Played: true}
	}
	mv := func(ids map[string]string, title string, year int) historyimport.Record {
		return historyimport.Record{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: ids, Title: title, Year: year, Played: true}
	}
	rep := f.importOnce(t,
		mv(map[string]string{"tmdb": "603"}, "Matrix", 1999),
		mv(map[string]string{"imdb": "tt0110912"}, "", 0),
		mv(map[string]string{"tvdb": "4242"}, "", 0),
		mv(nil, "LE FABULEUX destin d'amelie-poulain", 2001),
		mv(nil, "Nowhere To Be Found", 2001),
		ep(map[string]string{"tvdb": "121361"}, "", 0, 1, 1, nil),
		ep(map[string]string{"tvdb": "121361"}, "", 0, 1, 2, map[string]string{"tvdb": "121361"}),
		ep(map[string]string{"tmdb": "1"}, "dark", 2017, 0, 1, nil),
		ep(nil, "Flat Show", 0, 1, 3, nil),
		ep(map[string]string{"tmdb": "999"}, "Original Name", 2015, 2, 5, map[string]string{"tmdb": "777005"}),
		ep(map[string]string{"tvdb": "121361"}, "", 0, 9, 9, nil),
		ep(nil, "Bulk Show", 0, 1, 2, nil),
	)
	assert.Equal(t, historyimport.Counts{Received: 12, Imported: 10, Unmatched: 2}, rep.Counts)
	rows := f.rows(t)
	want := []string{"m-matrix", "m-matrix-4k", "m-pulp", "m-tvdb", "m-amelie", "e-got-101", "e-got-102", "e-dark-001", "e-flat-3", "e-odd-205", "e-bulk-102"}
	var got []string
	for id := range rows {
		got = append(got, id)
	}
	assert.ElementsMatch(t, want, got)
	require.Len(t, rep.UnmatchedItems, 2)
	assert.Equal(t, "Nowhere To Be Found", rep.UnmatchedItems[0].Title)
	assert.Equal(t, 9, rep.UnmatchedItems[1].Season)
}

func TestHistoryImport_TwiceIsANoOpAndLocalStateWins(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("hi-lib")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib))
	for _, id := range []string{"m1", "m2", "m3", "m4", "m5"} {
		mkItem(t, f.db, lib.ID, id, "", library.MovieItem, "Film "+id, 0, 2000, map[string]string{"tmdb": "10" + id[1:]})
	}
	local := time.Now().UTC().Truncate(time.Millisecond)
	put := func(item string, posMs int64, completed bool, count int, at time.Time) {
		wp := &playback.WatchProgress{ID: "wp-local-" + item, ProfileID: "hi-p", MediaItemID: shared.MediaItemID(item),
			Completed: completed, PlayCount: count, LastPlayedAt: at}
		if posMs > 0 {
			wp.Position = mustWPDuration(t, posMs)
		}
		require.NoError(t, f.wp.Upsert(ctx, wp))
	}
	put("m3", 0, true, 2, local.Add(-2*time.Hour)) // finished here, then started again on the source
	put("m4", 50*60_000, false, 0, local)          // further along here, and more recently
	put("m5", 10*60_000, false, 0, local)          // in progress here, the source says played three times

	old := local.Add(-30 * 24 * time.Hour)
	rec := func(tmdb string, played bool, posMs int64, count int, at time.Time) historyimport.Record {
		return historyimport.Record{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": tmdb},
			Played: played, PositionMs: posMs, DurationMs: 120 * 60_000, PlayCount: count, LastPlayedAt: at}
	}
	batch := []historyimport.Record{
		rec("101", true, 0, 2, old),                            // played, with a date
		rec("102", false, 30*60_000, 0, time.Time{}),           // in progress, date unknown
		rec("103", false, 20*60_000, 0, local.Add(-time.Hour)), // newer and unplayed: never un-completes
		rec("104", false, 20*60_000, 0, old),                   // an older position does not move back
		rec("105", true, 0, 3, old),
	}
	rep := f.importOnce(t, batch...)
	assert.Equal(t, 5, rep.Counts.Imported)
	first := f.rows(t)
	require.Len(t, first, 5)
	assert.Equal(t, wpRow{Completed: true, PlayCount: 2, LastPlayed: old}, first["m1"])
	assert.Equal(t, wpRow{Position: 30 * 60_000, LastPlayed: time.Unix(0, 0).UTC()}, first["m2"])
	assert.Equal(t, wpRow{Position: 20 * 60_000, Completed: true, PlayCount: 2, LastPlayed: local.Add(-time.Hour)}, first["m3"], "an import never un-completes")
	assert.Equal(t, wpRow{Position: 50 * 60_000, LastPlayed: local}, first["m4"], "a newer local position stays")
	assert.Equal(t, wpRow{Position: 10 * 60_000, Completed: true, PlayCount: 3, LastPlayed: local}, first["m5"])

	f.importOnce(t, batch...)
	second := f.rows(t)
	assert.Equal(t, first, second, "importing the same history again changes nothing")
	var n int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM watch_progress`).Scan(&n))
	assert.Equal(t, 5, n)
}

func TestHistoryImportRepo_MappingAndReport(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	got, err := f.store.ListMapping(ctx, histPlugin, histSource)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Alice", got[0].SourceUserName)
	require.NoError(t, f.store.ReplaceMapping(ctx, histPlugin, histSource, nil))
	got, err = f.store.ListMapping(ctx, histPlugin, histSource)
	require.NoError(t, err)
	assert.Empty(t, got)

	none, err := f.store.GetReport(ctx, histPlugin, histSource)
	require.NoError(t, err)
	assert.Nil(t, none)
	at := time.Now().UTC().Truncate(time.Second)
	rep := historyimport.Report{StartedAt: at, FinishedAt: at.Add(time.Minute), UsersTotal: 2, UsersDone: 2,
		Counts:         historyimport.Counts{Received: 3, Imported: 1, Unmatched: 2},
		UnmatchedItems: []historyimport.UnmatchedItem{{Kind: "movie", Title: "X", Year: 2000}},
		Errors:         []string{"Bob: down"}}
	require.NoError(t, f.store.SaveReport(ctx, histPlugin, histSource, rep))
	require.NoError(t, f.store.SaveReport(ctx, histPlugin, histSource, rep))
	back, err := f.store.GetReport(ctx, histPlugin, histSource)
	require.NoError(t, err)
	require.NotNil(t, back)
	assert.True(t, back.StartedAt.Equal(rep.StartedAt))
	assert.Equal(t, rep.Counts, back.Counts)
	assert.Equal(t, rep.UnmatchedItems, back.UnmatchedItems)
	assert.Equal(t, rep.Errors, back.Errors)
}

func TestHistoryImportRepo_AppliedReportRoundTripsThroughTheStatus(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	rep := historyimport.Report{StartedAt: at, FinishedAt: at.Add(time.Minute), UsersTotal: 1, UsersDone: 1,
		Counts:  historyimport.Counts{Received: 12, Imported: 12},
		Written: 9, AppliedBy: "usr-admin", AppliedByName: "admin",
		AppliedUsers: []historyimport.AppliedUser{{
			SourceUserName: "Alice", UserName: "alice", ProfileName: "Main",
			NewlyWatched: 5, PositionsNew: 2, PositionsReplaced: 1, PlayCountsRaised: 1, UpToDate: 3,
			Languages: true, FavoritesAdded: 4, RatingsSet: 2, PlaylistsCreated: 1, Parental: true,
		}}}
	require.NoError(t, f.store.SaveReport(ctx, histPlugin, histSource, rep))
	st, err := f.svc.Status(ctx, histPlugin, histSource)
	require.NoError(t, err)
	assert.Equal(t, historyimport.PhaseApplied, st.Phase)
	assert.Equal(t, rep.AppliedUsers, st.AppliedUsers)
	assert.Equal(t, 9, st.Written)
	assert.Equal(t, "usr-admin", st.AppliedBy)
	assert.Equal(t, "admin", st.AppliedByName)
	assert.True(t, st.FinishedAt.Equal(rep.FinishedAt))

	// A report stored before these fields existed still reads, without them.
	_, err = f.db.ExecContext(ctx, `UPDATE plugin_history_import_reports SET report = $2 WHERE plugin_id = $1`, histPlugin,
		`{"users_total":1,"users_done":1,"counts":{"received":3,"imported":2,"unmatched":1,"skipped_user":0,"ignored":0},"unmatched_items":null,"skipped_users":null,"errors":null}`)
	require.NoError(t, err)
	old, err := f.svc.Status(ctx, histPlugin, histSource)
	require.NoError(t, err)
	assert.Equal(t, 2, old.Counts.Imported)
	assert.Empty(t, old.AppliedUsers)
	assert.Zero(t, old.Written)
	assert.Empty(t, old.AppliedByName)
}

func TestHistoryImport_PreviewWritesNothingAndAStaleRowRefusesTheApply(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("hi-lib")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib))
	mkItem(t, f.db, lib.ID, "m1", "", library.MovieItem, "Film One", 0, 2000, map[string]string{"tmdb": "101"})
	mkItem(t, f.db, lib.ID, "m2", "", library.MovieItem, "Film Two", 0, 2000, map[string]string{"tmdb": "102"})
	mkItem(t, f.db, lib.ID, "s1", "", library.Series, "A Show", 0, 2010, map[string]string{"thetvdb": "55"})
	mkItem(t, f.db, lib.ID, "s1-2", "s1", library.Season, "Season 2", 2, 0, nil)
	mkItem(t, f.db, lib.ID, "e1-203", "s1-2", library.Episode, "Third", 3, 0, nil)
	local := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, f.wp.Upsert(ctx, &playback.WatchProgress{ID: "wp-l1", ProfileID: "hi-p", MediaItemID: "m1",
		Position: mustWPDuration(t, 5*60_000), LastPlayedAt: local.Add(-48 * time.Hour)}))
	before := f.rows(t)

	recs := []historyimport.Record{
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "101"}, Played: true, LastPlayedAt: local.Add(-time.Hour)},
		{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "102"}, PositionMs: 9 * 60_000, LastPlayedAt: local.Add(-time.Hour)},
		{SourceUserID: "src-1", Kind: historyimport.KindEpisode, ShowIDs: map[string]string{"tvdb": "55"}, Season: 2, Episode: 3, Played: true},
	}
	pv := f.previewOnce(t, recs...)
	assert.Equal(t, before, f.rows(t), "a preview writes nothing")
	rep, err := f.store.GetReport(ctx, histPlugin, histSource)
	require.NoError(t, err)
	assert.Nil(t, rep)
	require.Len(t, pv.Users, 1)
	u := pv.Users[0]
	assert.Equal(t, "Profile hi-p", u.ProfileName)
	assert.Equal(t, 3, u.Tally.Changes)
	assert.Equal(t, 1, u.Tally.PositionsReplaced, "the local position is older and the film now watched")
	byID := map[string]historyimport.PreviewItem{}
	for _, it := range u.Items {
		byID[it.MediaItemID] = it
	}
	assert.Equal(t, historyimport.ItemTitle{Kind: historyimport.KindEpisode, Title: "Third", SeriesTitle: "A Show", Season: 2, Episode: 3}, byID["e1-203"].ItemTitle)
	assert.Equal(t, historyimport.ItemTitle{Kind: historyimport.KindMovie, Title: "Film Two"}, byID["m2"].ItemTitle)
	assert.True(t, byID["m1"].Evey.Exists)
	assert.Equal(t, int64(5*60_000), byID["m1"].Evey.PositionMs)

	// Played on meanwhile: the apply refuses everything.
	require.NoError(t, f.wp.Upsert(ctx, &playback.WatchProgress{ID: "wp-l1", ProfileID: "hi-p", MediaItemID: "m1",
		Position: mustWPDuration(t, 6*60_000), LastPlayedAt: local}))
	moved := f.rows(t)
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, historyimport.ErrPreviewStale)
	assert.Equal(t, moved, f.rows(t), "nothing written")

	// A fresh preview applies exactly what it shows.
	pv = f.previewOnce(t, recs...)
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	after := f.rows(t)
	for _, it := range pv.Users[0].Items {
		got := after[it.MediaItemID]
		assert.Equal(t, wpRow{Position: it.Final.PositionMs, Completed: it.Final.Completed, PlayCount: it.Final.PlayCount,
			LastPlayed: it.Final.LastPlayedAt.UTC()}, got, it.MediaItemID)
	}
	assert.Equal(t, int64(6*60_000), after["m1"].Position, "the newer local position is kept")
	assert.True(t, after["m1"].Completed)

	again := f.previewOnce(t, recs...)
	assert.Zero(t, again.Tally.Changes, "re-preview after apply: nothing to change")
}

func TestHistoryStateRepo_WritesExactValuesAndRefusesARowThatAppeared(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("hi-lib")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib))
	mkItem(t, f.db, lib.ID, "m1", "", library.MovieItem, "Film One", 0, 2000, nil)
	mkItem(t, f.db, lib.ID, "m2", "", library.MovieItem, "Film Two", 0, 2000, nil)
	repo := postgres.NewHistoryStateRepository(f.db)
	at := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, f.wp.Upsert(ctx, &playback.WatchProgress{ID: "wp-x", ProfileID: "hi-p", MediaItemID: "m1",
		Completed: true, PlayCount: 4, Position: mustWPDuration(t, 70_000), LastPlayedAt: at}))
	k1 := historyimport.StateKey{ProfileID: "hi-p", MediaItemID: "m1"}
	k2 := historyimport.StateKey{ProfileID: "hi-p", MediaItemID: "m2"}

	got, err := repo.ReadStates(ctx, []historyimport.StateKey{k1, k2}, false)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, historyimport.WatchState{Exists: true, Completed: true, PlayCount: 4, PositionMs: 70_000, LastPlayedAt: at}, got[k1])

	// Exact values, even lower ones: nothing is merged.
	older := at.Add(-time.Hour)
	err = postgres.NewTxUnit(f.db).Do(ctx, func(ctx context.Context) error {
		if _, readErr := repo.ReadStates(ctx, []historyimport.StateKey{k1, k2}, true); readErr != nil {
			return readErr
		}
		return repo.WriteStates(ctx,
			[]historyimport.StateRow{{Key: k1, State: historyimport.WatchState{PlayCount: 1, LastPlayedAt: older}}},
			[]historyimport.StateRow{{Key: k2, State: historyimport.WatchState{PositionMs: 90_000, LastPlayedAt: older}}})
	})
	require.NoError(t, err)
	rows := f.rows(t)
	assert.Equal(t, wpRow{PlayCount: 1, LastPlayed: older}, rows["m1"])
	assert.Equal(t, wpRow{Position: 90_000, LastPlayed: older}, rows["m2"])

	err = postgres.NewTxUnit(f.db).Do(ctx, func(ctx context.Context) error {
		return repo.WriteStates(ctx, nil, []historyimport.StateRow{{Key: k2, State: historyimport.WatchState{Completed: true}}})
	})
	require.ErrorIs(t, err, historyimport.ErrPreviewStale)
	assert.Equal(t, rows, f.rows(t))
}

// mkFile gives an item its file.
func mkFile(t *testing.T, db *sql.DB, item, path string, size int64) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO media_files (media_item_id, file_path, file_size) VALUES ($1, $2, $3)`, item, path, size)
	require.NoError(t, err)
}

// mediaDigest is a digest of every row of the media tables.
func mediaDigest(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out string
	require.NoError(t, db.QueryRow(`SELECT
		(SELECT COALESCE(md5(string_agg(row_to_json(x)::text, '|' ORDER BY x.id)), '') FROM media_items x) ||
		(SELECT COALESCE(md5(string_agg(row_to_json(x)::text, '|' ORDER BY x.media_item_id)), '') FROM media_catalog x) ||
		(SELECT COALESCE(md5(string_agg(row_to_json(x)::text, '|' ORDER BY x.media_item_id)), '') FROM media_files x) ||
		(SELECT COALESCE(md5(string_agg(row_to_json(x)::text, '|' ORDER BY x.id)), '') FROM libraries x)`).Scan(&out))
	return out
}

func TestHistoryImport_MatchesByFileFirstAndWritesOnlyWatchProgress(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	films, tv := newTestLibrary("hi-films"), newTestLibrary("hi-tv")
	films.Paths = []string{"/media/films"}
	tv.Paths = []string{"/media/tv/"}
	tv.Type = library.TVShow
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, films))
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, tv))
	db := f.db
	mkItem(t, db, films.ID, "m-file", "", library.MovieItem, "The Matrix Reloaded", 0, 2003, map[string]string{"tmdb": "604"})
	mkFile(t, db, "m-file", "/media/films/The Matrix (1999)/matrix.mkv", 1000)
	mkItem(t, db, films.ID, "m-other", "", library.MovieItem, "The Matrix", 0, 1999, map[string]string{"tmdb": "603"})
	mkItem(t, db, films.ID, "m-dune-hd", "", library.MovieItem, "Dune", 0, 2021, nil)
	mkFile(t, db, "m-dune-hd", "/media/films/Dune (2021)/Dune - 1080p.mkv", 10)
	mkItem(t, db, films.ID, "m-dune-4k", "", library.MovieItem, "Dune", 0, 2021, nil)
	mkFile(t, db, "m-dune-4k", "/media/films/Dune (2021)/Dune - 2160p.mkv", 50)
	mkItem(t, db, films.ID, "m-name-a", "", library.MovieItem, "Heat", 0, 1995, nil)
	mkFile(t, db, "m-name-a", "/media/films/A/movie.mkv", 700)
	mkItem(t, db, films.ID, "m-name-b", "", library.MovieItem, "Ran", 0, 1985, nil)
	mkFile(t, db, "m-name-b", "/media/films/B/movie.mkv", 900)
	mkItem(t, db, films.ID, "m-ids", "", library.MovieItem, "By Ids", 0, 2000, map[string]string{"tmdb": "101"})
	mkItem(t, db, films.ID, "m-title", "", library.MovieItem, "Brazil", 0, 1985, nil)
	mkItem(t, db, tv.ID, "s-show", "", library.Series, "Show", 0, 2010, map[string]string{"thetvdb": "500"})
	mkItem(t, db, tv.ID, "s-show-1", "s-show", library.Season, "Season 1", 1, 0, nil)
	mkItem(t, db, tv.ID, "e-pilot", "s-show-1", library.Episode, "Pilot", 1, 0, nil)
	mkFile(t, db, "e-pilot", "/media/tv/Show/Season 1/pilot.mkv", 3)

	idx, err := postgres.NewHistoryMatchRepository(db).FileIndex(ctx)
	require.NoError(t, err)
	byItem := map[string]historyimport.FileEntry{}
	for _, e := range idx {
		byItem[e.MediaItemID] = e
	}
	assert.Equal(t, historyimport.FileEntry{MediaItemID: "e-pilot", Path: "/media/tv/Show/Season 1/pilot.mkv",
		RelativePath: "Show/Season 1/pilot.mkv", Size: 3, IDs: map[string]string{},
		ShowIDs: map[string]string{"thetvdb": "500"}}, byItem["e-pilot"])
	assert.Equal(t, "The Matrix (1999)/matrix.mkv", byItem["m-file"].RelativePath)
	assert.Equal(t, map[string]string{"tmdb": "604"}, byItem["m-file"].IDs)
	before := mediaDigest(t, db)

	rec := func(kind string, files ...historyimport.SourceFile) historyimport.Record {
		return historyimport.Record{SourceUserID: "src-1", Kind: kind, Played: true, Files: files}
	}
	matrix := rec(historyimport.KindMovie, historyimport.SourceFile{Path: "/srv/jf/Movies/The Matrix (1999)/matrix.mkv",
		RelativePath: "The Matrix (1999)/matrix.mkv", Size: 1000})
	matrix.IDs, matrix.Title, matrix.Year = map[string]string{"tmdb": "603"}, "The Matrix", 1999
	dune := rec(historyimport.KindMovie,
		historyimport.SourceFile{RelativePath: "Dune (2021)/Dune - 1080p.mkv"},
		historyimport.SourceFile{RelativePath: "Dune (2021)/Dune - 2160p.mkv"})
	bySize := rec(historyimport.KindMovie, historyimport.SourceFile{Path: "/other/movie.mkv", Size: 900})
	pilot := rec(historyimport.KindEpisode, historyimport.SourceFile{Path: "/x/Show/Season 1/pilot.mkv", RelativePath: "Show/Season 1/pilot.mkv"})
	pilot.ShowIDs = map[string]string{"tvdb": "501"}
	byIDs := rec(historyimport.KindMovie, historyimport.SourceFile{RelativePath: "Gone/gone.mkv", Size: 5})
	byIDs.IDs = map[string]string{"tmdb": "101"}
	byTitle := rec(historyimport.KindMovie, historyimport.SourceFile{Path: "/x/movie.mkv", Size: 1})
	byTitle.Title, byTitle.Year = "Brazil", 1985

	pv := f.previewOnce(t, matrix, dune, bySize, pilot, byIDs, byTitle)
	require.Len(t, pv.Users, 1)
	u := pv.Users[0]
	assert.Equal(t, [4]int{4, 1, 1, 2}, [4]int{u.MatchedByFile, u.MatchedByIDs, u.MatchedByTitle, u.DivergentIDs})
	div := map[string]historyimport.DivergentItem{}
	for _, d := range u.DivergentItems {
		div[d.MediaItemID] = d
	}
	assert.Equal(t, map[string]string{"tmdb": "604"}, div["m-file"].EveyIDs)
	assert.Equal(t, "The Matrix Reloaded", div["m-file"].Title)
	assert.Equal(t, map[string]string{"show.thetvdb": "500"}, div["e-pilot"].EveyIDs)

	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	var got []string
	for id := range f.rows(t) {
		got = append(got, id)
	}
	assert.ElementsMatch(t, []string{"m-file", "m-dune-hd", "m-dune-4k", "m-name-b", "e-pilot", "m-ids", "m-title"}, got,
		"the file's item, never the one the divergent ids name")
	assert.Equal(t, before, mediaDigest(t, db), "the import changes no media, catalog, file or library row")
}

// profileLanguages reads both places the profile keeps its languages.
func (f *historyFixture) profileLanguages(t *testing.T) (audio, subtitle []string, prefs map[string]string) {
	t.Helper()
	var raw []byte
	require.NoError(t, f.db.QueryRow(`SELECT audio_languages, subtitle_languages, preferences FROM profiles WHERE id = 'hi-p'`).
		Scan(pq.Array(&audio), pq.Array(&subtitle), &raw))
	require.NoError(t, json.Unmarshal(raw, &prefs))
	return audio, subtitle, prefs
}

func TestHistoryImport_LanguagesWrittenInBothPlacesOnlyWhenListed(t *testing.T) {
	f, cleanup := newHistoryFixture(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("hi-lib")
	require.NoError(t, postgres.NewLibraryRepository(f.db).Create(ctx, lib))
	mkItem(t, f.db, lib.ID, "m1", "", library.MovieItem, "Film One", 0, 2000, map[string]string{"tmdb": "101"})
	_, err := f.db.Exec(`UPDATE profiles SET audio_languages = '{de}', preferences = '{"lang":"en","audio_languages":"de"}' WHERE id = 'hi-p'`)
	require.NoError(t, err)
	f.asker.users = []plugin.HistoryUser{{ID: "src-1", Name: "Alice", AudioLanguage: "fre", SubtitleLanguage: "eng", SubtitleMode: "Always"}}
	rec := historyimport.Record{SourceUserID: "src-1", Kind: historyimport.KindMovie, IDs: map[string]string{"tmdb": "101"}, Played: true,
		LastPlayedAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)}

	pv := f.previewOnce(t, rec)
	require.Len(t, pv.Users, 1)
	u := pv.Users[0]
	assert.Equal(t, historyimport.Languages{Audio: "fr", Subtitle: "en"}, u.SourceLanguages)
	assert.Equal(t, historyimport.Languages{Audio: "de"}, u.ProfileLanguages)
	assert.True(t, u.LanguagesChange)

	// Not listed: the history is written, the languages are not.
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	audio, sub, prefs := f.profileLanguages(t)
	assert.Equal(t, []string{"de"}, audio)
	assert.Empty(t, sub)
	assert.Equal(t, "de", prefs["audio_languages"])
	assert.True(t, f.rows(t)["m1"].Completed)

	// Changed on the profile after the preview: everything refused.
	pv = f.previewOnce(t)
	_, err = f.db.Exec(`UPDATE profiles SET preferences = preferences || '{"subtitle_languages":"it"}' WHERE id = 'hi-p'`)
	require.NoError(t, err)
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, []string{"src-1"}, "admin")
	require.ErrorIs(t, err, historyimport.ErrPreviewStale)
	audio, _, prefs = f.profileLanguages(t)
	assert.Equal(t, []string{"de"}, audio, "nothing written")
	assert.Equal(t, "it", prefs["subtitle_languages"])

	// Listed on a fresh preview: both places hold the source's, the rest of
	// the preferences is kept.
	_, err = f.db.Exec(`DELETE FROM watch_progress WHERE profile_id = 'hi-p'`)
	require.NoError(t, err)
	pv = f.previewOnce(t, rec)
	assert.Equal(t, historyimport.Languages{Audio: "de", Subtitle: "it"}, pv.Users[0].ProfileLanguages)
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, nil, []string{"src-1"}, "admin")
	require.NoError(t, err)
	audio, sub, prefs = f.profileLanguages(t)
	assert.Equal(t, []string{"fr"}, audio)
	assert.Equal(t, []string{"en"}, sub)
	assert.Equal(t, map[string]string{"lang": "en", "audio_languages": "fr", "subtitle_languages": "en"}, prefs)
	assert.True(t, f.rows(t)["m1"].Completed, "in the same apply as the history")

	// Listed but excluded: refused, nothing written.
	pv = f.previewOnce(t)
	_, err = f.svc.Apply(ctx, histPlugin, histSource, pv.ID, []string{"src-1"}, []string{"src-1"}, "admin")
	var le *historyimport.LanguagesError
	require.ErrorAs(t, err, &le)
}
