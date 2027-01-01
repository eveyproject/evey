package postgres_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/feed"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Recommended must return only items sharing at least one of the profile's
// genres (the GIN ?| pre-filter must be behaviour-equivalent to the old
// per-row score>=1 filter).
func TestFeedQuerier_Recommended_GenrePrefilter(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	ctx := context.Background()

	lib := newTestLibrary("recolib")
	require.NoError(t, libRepo.Create(ctx, lib))
	mk := func(id string, genres []string) {
		it := newTestMediaItem(id, lib.ID)
		it.Catalog.Genres = genres
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mk("rec-a", []string{"Action", "Drama"})
	mk("rec-b", []string{"Comedy"})
	mk("rec-c", []string{"Action"})

	items, err := fq.Recommended(ctx, "prf-x", []string{"Action"}, 10)
	require.NoError(t, err)
	got := map[string]bool{}
	for _, it := range items {
		got[string(it.MediaItemID)] = true
	}
	assert.True(t, got["rec-a"], "rec-a shares Action")
	assert.True(t, got["rec-c"], "rec-c shares Action")
	assert.False(t, got["rec-b"], "rec-b shares no genre and must be excluded")
}

// The recommended rail's card prints the year and the audience score: both
// ride on the FeedItem, read in one catalog lookup, and an item without them
// keeps zeros instead of dropping out of the rail.
func TestFeedQuerier_Recommended_CarriesYearAndRating(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	ctx := context.Background()

	lib := newTestLibrary("ratedlib")
	require.NoError(t, libRepo.Create(ctx, lib))
	rated := newTestMediaItem("rated-a", lib.ID)
	rated.Catalog.Year = new(1999)
	rated.Classification = &library.MediaClassification{CommunityRating: new(7.4)}
	require.NoError(t, itemRepo.Create(ctx, rated))
	require.NoError(t, itemRepo.Create(ctx, newTestMediaItem("bare-b", lib.ID)))

	items, err := fq.Recommended(ctx, "prf-x", []string{"Action"}, 10)
	require.NoError(t, err)
	byID := map[string]*feed.FeedItem{}
	for _, it := range items {
		byID[string(it.MediaItemID)] = it
	}
	require.Contains(t, byID, "rated-a")
	require.Contains(t, byID, "bare-b")
	assert.Equal(t, 1999, byID["rated-a"].Year)
	assert.InDelta(t, 7.4, byID["rated-a"].CommunityRating, 1e-9)
	assert.Zero(t, byID["bare-b"].Year)
	assert.Zero(t, byID["bare-b"].CommunityRating)
}

// SimilarItems must return only items sharing a genre with the target, ranked
// by the number of shared genres, excluding the target itself - and only those
// at the best level of match available (two shared genres at most): a title
// sharing one genre of two is dropped while another shares both.
func TestFeedQuerier_SimilarItems_GenrePrefilter(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	ctx := context.Background()

	lib := newTestLibrary("simlib")
	require.NoError(t, libRepo.Create(ctx, lib))
	mk := func(id string, genres []string) {
		it := newTestMediaItem(id, lib.ID)
		it.Catalog.Genres = genres
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mk("sim-t", []string{"Action", "Drama"}) // target
	mk("sim-a", []string{"Action"})          // shares 1
	mk("sim-b", []string{"Comedy"})          // shares 0
	mk("sim-c", []string{"Action", "Drama"}) // shares 2
	mk("sim-e", []string{"Drama", "Action"}) // shares 2

	items, err := fq.SimilarItems(ctx, "sim-t", "prf-x", 10)
	require.NoError(t, err)

	scores := map[string]int{}
	for _, it := range items {
		scores[string(it.MediaItemID)] = it.Score
	}
	_, hasTarget := scores["sim-t"]
	assert.False(t, hasTarget, "the target itself must be excluded")
	_, hasB := scores["sim-b"]
	assert.False(t, hasB, "an item sharing no genre must be excluded")
	_, hasA := scores["sim-a"]
	assert.False(t, hasA, "sim-a shares one genre of two while sim-c and sim-e share both")
	assert.Equal(t, 2, scores["sim-c"], "sim-c shares 2 genres")
	assert.Equal(t, 2, scores["sim-e"], "sim-e shares 2 genres")

	// Nothing better than one shared genre of two: no row rather than a lie.
	mk("one-t", []string{"Western", "Music"})
	mk("one-a", []string{"Western"})
	items, err = fq.SimilarItems(ctx, "one-t", "prf-x", 10)
	require.NoError(t, err)
	assert.Empty(t, items)
}

// A catch-all genre alone is no link: a western is not similar to a
// science-fiction film because both are dramas, nor to an animated series because both
// are family viewing (Bonanza on the demo, 2026-10-01).
func TestFeedQuerier_SimilarItems_CatchAllGenreAloneIsNoLink(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	ctx := context.Background()

	lib := newTestLibrary("weslib")
	require.NoError(t, libRepo.Create(ctx, lib))
	mk := func(id string, genres []string) {
		it := newTestMediaItem(id, lib.ID)
		it.Catalog.Genres = genres
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mk("wes-t", []string{"Western", "Action & Adventure", "Drama", "Family"})
	mk("wes-scifi", []string{"Drama", "Science Fiction"})
	mk("wes-animation", []string{"Animation", "Comedy", "Family"})
	mk("wes-quest", []string{"Fantasy", "Adventure"})
	items, err := fq.SimilarItems(ctx, "wes-t", "prf-x", 10)
	require.NoError(t, err)
	got := []string{}
	for _, it := range items {
		got = append(got, string(it.MediaItemID))
	}
	assert.Empty(t, got, "Drama, Family or a lone Adventure is no neighbour for a western")

	// A target with nothing but catch-alls still finds its matches.
	mk("dra-t", []string{"Drama"})
	items, err = fq.SimilarItems(ctx, "dra-t", "prf-x", 10)
	require.NoError(t, err)
	assert.NotEmpty(t, items, "a pure drama is still similar to dramas")
}

// A series carries TMDB's combined genres ("Sci-Fi & Fantasy") where a film
// carries each half: the two must meet, or an animated series only ever matched
// films on "Animation".
func TestFeedQuerier_SimilarItems_SeriesGenresMeetFilmGenres(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	ctx := context.Background()

	lib := newTestLibrary("famlib")
	require.NoError(t, libRepo.Create(ctx, lib))
	mk := func(id string, genres []string) {
		it := newTestMediaItem(id, lib.ID)
		it.Catalog.Genres = genres
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mk("fam-series", []string{"Animation", "Sci-Fi & Fantasy"})
	mk("fam-film", []string{"Animation", "Science Fiction"})
	mk("fam-comedy", []string{"Animation", "Comedy"})

	items, err := fq.SimilarItems(ctx, "fam-series", "prf-x", 10)
	require.NoError(t, err)
	require.Len(t, items, 1, "only the film sharing both genres, through the family")
	assert.Equal(t, "fam-film", string(items[0].MediaItemID))
	assert.Equal(t, 2, items[0].Score)
}

// seedSeries builds series -> season -> episodes with index numbers, each
// episode with a file of the given duration, and returns the episode ids.
func seedSeries(t *testing.T, itemRepo *postgres.MediaItemRepository, libID shared.LibraryID, prefix string, seasonNo int, episodes int, dur time.Duration) (seriesID string, episodeIDs []string) {
	t.Helper()
	ctx := context.Background()
	series := newTestMediaItem(prefix+"-series", libID)
	series.Type = library.Series
	require.NoError(t, itemRepo.Create(ctx, series))
	season := newTestMediaItem(prefix+"-s"+string(rune('0'+seasonNo)), libID)
	season.Type = library.Season
	season.ParentID = string(series.ID)
	season.IndexNumber = new(seasonNo)
	require.NoError(t, itemRepo.Create(ctx, season))
	d, err := shared.NewDurationFromTime(dur)
	require.NoError(t, err)
	for i := 1; i <= episodes; i++ {
		ep := newTestMediaItem(prefix+"-e"+string(rune('0'+i)), libID)
		ep.Type = library.Episode
		ep.ParentID = string(season.ID)
		ep.IndexNumber = new(i)
		ep.File = &library.MediaFile{Path: "/media/" + string(ep.ID) + ".mkv", Duration: d}
		require.NoError(t, itemRepo.Create(ctx, ep))
		episodeIDs = append(episodeIDs, string(ep.ID))
	}
	return string(series.ID), episodeIDs
}

func seedProgress(t *testing.T, db *sql.DB, profileID, mediaItemID string, position time.Duration, completed bool, at time.Time) {
	t.Helper()
	pos, err := shared.NewDurationFromTime(position)
	require.NoError(t, err)
	require.NoError(t, postgres.NewWatchProgressRepository(db).Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-" + profileID + "-" + mediaItemID, ProfileID: shared.ProfileID(profileID), MediaItemID: shared.MediaItemID(mediaItemID),
		Position: pos, Completed: completed, PlayCount: 1, LastPlayedAt: at,
	}))
}

// The home "continue watching" row: a film resumes only past the rail floor,
// a completed film is gone, an in-progress episode resumes, and a series the
// profile has touched offers its first unwatched episode - once per series.
func TestFeedQuerier_ContinueWatching_AndNextEpisode(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	u := newTestUser("feed-u")
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	p := newTestProfile("feed-p", u.ID)
	require.NoError(t, postgres.NewProfileRepository(db).Create(ctx, p))
	lib := newTestLibrary("feedlib")
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)

	twoHours, _ := shared.NewDurationFromTime(2 * time.Hour)
	mk := func(id string) {
		it := newTestMediaItem(id, lib.ID)
		it.File = &library.MediaFile{Path: "/media/" + id + ".mkv", Duration: twoHours}
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mk("feed-resume")
	mk("feed-sampled")
	mk("feed-done")
	now := time.Now().UTC().Truncate(time.Millisecond)
	seedProgress(t, db, "feed-p", "feed-resume", 30*time.Minute, false, now.Add(-time.Hour))
	seedProgress(t, db, "feed-p", "feed-sampled", 2*time.Minute, false, now)
	seedProgress(t, db, "feed-p", "feed-done", 2*time.Hour, true, now)

	_, eps := seedSeries(t, itemRepo, lib.ID, "feedA", 1, 3, 40*time.Minute)
	seedProgress(t, db, "feed-p", eps[0], 40*time.Minute, true, now.Add(-2*time.Hour))
	seedProgress(t, db, "feed-p", eps[1], 10*time.Minute, false, now.Add(-30*time.Minute))
	_, epsB := seedSeries(t, itemRepo, lib.ID, "feedB", 1, 2, 40*time.Minute)
	seedProgress(t, db, "feed-p", epsB[0], 40*time.Minute, true, now.Add(-3*time.Hour))
	// Its specials, season 0, never watched: they do not come before the next
	// episode of the season under way.
	specials := newTestMediaItem("feedB-specials", lib.ID)
	specials.Type, specials.ParentID, specials.IndexNumber = library.Season, "feedB-series", new(0)
	require.NoError(t, itemRepo.Create(ctx, specials))
	special := newTestMediaItem("feedB-special", lib.ID)
	special.Type, special.ParentID, special.IndexNumber = library.Episode, string(specials.ID), new(1)
	require.NoError(t, itemRepo.Create(ctx, special))
	// Series C has two episodes started: only the most recently played one shows.
	_, epsC := seedSeries(t, itemRepo, lib.ID, "feedC", 1, 3, 40*time.Minute)
	seedProgress(t, db, "feed-p", epsC[0], 10*time.Minute, false, now.Add(-5*time.Hour))
	seedProgress(t, db, "feed-p", epsC[1], 10*time.Minute, false, now.Add(-4*time.Hour))

	items, err := fq.ContinueWatching(ctx, "feed-p", 20)
	require.NoError(t, err)
	got := map[string]*feed.FeedItem{}
	for _, it := range items {
		got[string(it.MediaItemID)] = it
	}
	require.Contains(t, got, "feed-resume", "a film past the resume floor")
	assert.Equal(t, (30 * time.Minute).Milliseconds(), got["feed-resume"].Position.Milliseconds())
	assert.NotContains(t, got, "feed-sampled", "2 minutes is below the rail floor")
	assert.NotContains(t, got, "feed-done", "a completed film is not resumable")
	require.Contains(t, got, eps[1], "the in-progress episode resumes")
	assert.Equal(t, 1, got[eps[1]].SeasonNumber)
	assert.Equal(t, 2, got[eps[1]].EpisodeNumber)
	// One card per series (decided 2026-09-26): a series resuming an episode
	// gets no next-up card for its following episode.
	assert.NotContains(t, got, eps[2], "no second card for a series already resuming an episode")
	require.Contains(t, got, epsC[1], "the most recently played of two started episodes")
	assert.NotContains(t, got, epsC[0], "one card per series, even with two episodes started")
	assert.NotContains(t, got, epsC[2])
	require.Contains(t, got, epsB[1], "series B: the first unwatched episode is offered")
	assert.NotContains(t, got, epsB[0])
	assert.Zero(t, got[epsB[1]].Position.Milliseconds())

	next, err := fq.NextEpisode(ctx, "feed-p", 20)
	require.NoError(t, err)
	nextIDs := make([]string, 0, len(next))
	for _, it := range next {
		nextIDs = append(nextIDs, string(it.MediaItemID))
	}
	assert.ElementsMatch(t, []string{eps[1], epsB[1]}, nextIDs, "one next episode per series with a completed episode: the first not completed")

	// "Resume playback" is the same set ordered by the last interaction
	// (a next-up card dated by the series' last completed episode), with the
	// limit taking the most recent first.
	resume, err := fq.ResumePlayback(ctx, "feed-p", 20)
	require.NoError(t, err)
	resumeIDs := make([]string, 0, len(resume))
	for _, it := range resume {
		resumeIDs = append(resumeIDs, string(it.MediaItemID))
	}
	assert.Equal(t, []string{eps[1], "feed-resume", epsB[1], epsC[1]}, resumeIDs)
	top, err := fq.ResumePlayback(ctx, "feed-p", 2)
	require.NoError(t, err)
	require.Len(t, top, 2)
	assert.Equal(t, eps[1], string(top[0].MediaItemID))
	assert.Equal(t, "feed-resume", string(top[1].MediaItemID))

	// Another profile sees none of this.
	other, err := fq.ContinueWatching(ctx, "feed-nobody", 20)
	require.NoError(t, err)
	assert.Empty(t, other)
	other, err = fq.ResumePlayback(ctx, "feed-nobody", 20)
	require.NoError(t, err)
	assert.Empty(t, other)
}

// "Recently added": a film by its own added_at, a series by its NEWEST
// episode (an old show with a fresh episode re-surfaces), a fully watched
// film leaves the row, and a series leaves only once EVERY episode is
// completed - a new episode brings it back.
func TestFeedQuerier_RecentlyAdded_WindowAndWatchedFilter(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	u := newTestUser("ra-u")
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	p := newTestProfile("ra-p", u.ID)
	require.NoError(t, postgres.NewProfileRepository(db).Create(ctx, p))
	lib := newTestLibrary("ralib")
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	itemRepo := postgres.NewMediaItemRepository(db)
	fq := postgres.NewFeedQuerier(db)
	// The window is measured against the database's NOW(), so the reference
	// date is read there, and every date sits hours away from a window edge:
	// neither a clock gap with the test process nor the run time moves an
	// item across it.
	var now time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT NOW()`).Scan(&now))
	now = now.UTC().Truncate(time.Millisecond)

	mkMovie := func(id string, added time.Time) {
		it := newTestMediaItem(id, lib.ID)
		it.AddedAt = added
		require.NoError(t, itemRepo.Create(ctx, it))
	}
	mkMovie("ra-fresh", now.Add(-36*time.Hour))
	mkMovie("ra-old", now.Add(-90*24*time.Hour))
	mkMovie("ra-watched", now.Add(-2*time.Hour))
	seedProgress(t, db, "ra-p", "ra-watched", 2*time.Hour, true, now)

	// An old series whose latest episode landed yesterday.
	seriesID, eps := seedSeries(t, itemRepo, lib.ID, "raS", 1, 2, 40*time.Minute)
	_, err := db.ExecContext(ctx, `UPDATE media_items SET added_at = $1 WHERE id = $2`, now.Add(-200*24*time.Hour), seriesID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE media_items SET added_at = $1 WHERE id = $2`, now.Add(-200*24*time.Hour), eps[0])
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE media_items SET added_at = $1 WHERE id = $2`, now.Add(-12*time.Hour), eps[1])
	require.NoError(t, err)

	ids := func(items []*feed.FeedItem) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, string(it.MediaItemID))
		}
		return out
	}
	items, err := fq.RecentlyAdded(ctx, "ra-p", 30, 20)
	require.NoError(t, err)
	assert.Equal(t, []string{seriesID, "ra-fresh"}, ids(items), "newest first; the old film is outside the window, the watched film is hidden, the series rides its newest episode")

	// Without a profile nothing is filtered on watch state.
	items, err = fq.RecentlyAdded(ctx, "", 30, 20)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{seriesID, "ra-fresh", "ra-watched"}, ids(items))

	// Completing every episode hides the series; a new episode brings it back.
	seedProgress(t, db, "ra-p", eps[0], 40*time.Minute, true, now)
	seedProgress(t, db, "ra-p", eps[1], 40*time.Minute, true, now)
	items, err = fq.RecentlyAdded(ctx, "ra-p", 30, 20)
	require.NoError(t, err)
	assert.Equal(t, []string{"ra-fresh"}, ids(items))
	e3 := newTestMediaItem("raS-e3", lib.ID)
	e3.Type = library.Episode
	e3.ParentID = "raS-s1"
	e3.IndexNumber = new(3)
	e3.AddedAt = now
	require.NoError(t, itemRepo.Create(ctx, e3))
	items, err = fq.RecentlyAdded(ctx, "ra-p", 30, 20)
	require.NoError(t, err)
	assert.Equal(t, []string{seriesID, "ra-fresh"}, ids(items), "an unwatched new episode re-surfaces the series, first")

	// The window is honoured: a 1-day window drops the film added a day and a
	// half ago.
	items, err = fq.RecentlyAdded(ctx, "", 1, 20)
	require.NoError(t, err)
	assert.Equal(t, []string{seriesID, "ra-watched"}, ids(items))
}
