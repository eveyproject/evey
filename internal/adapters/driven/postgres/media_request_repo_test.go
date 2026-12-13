package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// The media-request search must flag titles the server already holds, matched
// on provider id ONLY: a title match would flag remakes and same-name releases,
// silently blocking a legitimate request.
func TestLibraryLookupRepo_FindByProviderIDs(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	lookup := postgres.NewLibraryLookupRepository(db)
	ctx := context.Background()

	lib := newTestLibrary("lookuplib")
	require.NoError(t, libRepo.Create(ctx, lib))

	movie := newTestMediaItem("lookupmovie", lib.ID)
	movie.Type = library.MovieItem
	movie.Catalog = &library.MediaCatalog{ProviderIDs: map[string]string{"tmdb": "438631", "imdb": "tt1160419"}}
	require.NoError(t, itemRepo.Create(ctx, movie))

	got, err := lookup.FindByProviderIDs(ctx, "movie", []string{"tmdb:438631", "tmdb:999999"})
	require.NoError(t, err)
	assert.Equal(t, string(movie.ID), got["tmdb:438631"], "the held title resolves to its media item")
	assert.NotContains(t, got, "tmdb:999999", "an unheld id must not be flagged")

	// A second id on the SAME row must not credit a candidate nobody asked about.
	got, err = lookup.FindByProviderIDs(ctx, "movie", []string{"tmdb:438631"})
	require.NoError(t, err)
	assert.Len(t, got, 1)

	// Type-scoped: the same id under the series vocabulary is a different thing.
	got, err = lookup.FindByProviderIDs(ctx, "tv", []string{"tmdb:438631"})
	require.NoError(t, err)
	assert.Empty(t, got, "a movie must not answer a series lookup")

	// A MusicBrainz key is no movie id.
	got, err = lookup.FindByProviderIDs(ctx, "music", []string{"tmdb:438631"})
	require.NoError(t, err)
	assert.Empty(t, got, "a movie must not answer a music lookup")
}

// A music request names a MusicBrainz release group. It is held when one edition
// of it is complete in a music library, matched on the release group the tracks
// are tagged with: never on the title, never on another kind of MusicBrainz id.
func TestLibraryLookupRepo_FindByProviderIDs_Music(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	lib := newTestLibrary("musiclookup")
	lib.Type = library.Music
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	tracks := postgres.NewMusicTrackRepository(db)
	lookup := postgres.NewLibraryLookupRepository(db)

	const (
		complete = "f5093c06-23e3-404f-aeaa-40f72885ee3a"
		partial  = "a1a1a1a1-0000-4000-8000-000000000001"
		release  = "b2b2b2b2-0000-4000-8000-000000000002"
	)
	add := func(id, rg, rel, folder string, n, total int) {
		tr := newTestTrack(id, lib.ID, "Song "+id, "Artist", "Album")
		tr.FilePath, tr.AlbumFolder = folder+"/"+id+".flac", folder
		tr.MBReleaseGroupID, tr.MBReleaseID, tr.TrackNumber, tr.TrackTotal, tr.DiscTotal = rg, rel, n, total, 1
		_, err := tracks.Upsert(ctx, tr)
		require.NoError(t, err)
	}
	add("c1", complete, "", "/music/full", 1, 2)
	add("c2", complete, "", "/music/full", 2, 2)
	add("p1", partial, "", "/music/half", 1, 2)
	// The release (edition) id of a complete album is no release group.
	add("r1", "", release, "/music/rel", 1, 1)

	keys := []string{"musicbrainz:" + complete, "musicbrainz:" + partial, "musicbrainz:" + release, "tmdb:1"}
	got, err := lookup.FindByProviderIDs(ctx, "music", keys)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"musicbrainz:" + complete: ""}, got,
		"only the complete release group is held, and an album has no media item")

	// The same id under the movie vocabulary is nothing.
	got, err = lookup.FindByProviderIDs(ctx, "movie", []string{"musicbrainz:" + complete})
	require.NoError(t, err)
	assert.Empty(t, got)
}

// seedRequestOwner creates the user + profile the media_requests foreign keys
// require, and returns the repo under test.
func seedRequestOwner(t *testing.T, db *sql.DB, suffix string) (*postgres.MediaRequestRepository, shared.UserID, shared.ProfileID) {
	t.Helper()
	ctx := context.Background()
	u := newTestUser("mru" + suffix)
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	p := newTestProfile("mrp"+suffix, u.ID)
	require.NoError(t, postgres.NewProfileRepository(db).Create(ctx, p))
	return postgres.NewMediaRequestRepository(db), u.ID, p.ID
}

func newTestRequest(id, providerID string, status mediarequest.Status, userID shared.UserID, profileID shared.ProfileID) *mediarequest.Request {
	now := time.Now().UTC().Truncate(time.Millisecond)
	return &mediarequest.Request{
		ID:         id,
		ProfileID:  profileID,
		UserID:     string(userID),
		MediaType:  mediarequest.MediaTypeMovie,
		Provider:   "tmdb",
		ProviderID: providerID,
		Title:      "Some Movie",
		Status:     status,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// The duplicate guard used to be a plain (non-unique) index, with the service
// doing a read-then-write around it and nothing in between. Two concurrent
// calls - a double-click, a client retry - both passed the check and both
// inserted, leaving two identical open requests in the operator's moderation
// queue. This proves the database now refuses the second one, and that the
// loser gets the domain error rather than a raw driver failure.
func TestMediaRequestRepo_DuplicateOpenRequestIsRejected(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "dupe")

	require.NoError(t, repo.Create(ctx, newTestRequest("req-1", "900001", mediarequest.StatusPending, uid, pid)))

	err := repo.Create(ctx, newTestRequest("req-2", "900001", mediarequest.StatusPending, uid, pid))
	require.ErrorIs(t, err, mediarequest.ErrDuplicate)
}

// A rejected request must not block asking again - that is what "open" means in
// HasOpenRequest, and the partial index has to agree with it or the two
// disagree about the same rule.
func TestMediaRequestRepo_RejectedDoesNotBlockReRequest(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "rej")

	require.NoError(t, repo.Create(ctx, newTestRequest("req-1", "900001", mediarequest.StatusRejected, uid, pid)))
	require.NoError(t, repo.Create(ctx, newTestRequest("req-2", "900001", mediarequest.StatusPending, uid, pid)),
		"a previously rejected title must be requestable again")
}

// Free-text requests carry no provider id, so they have no identity to
// deduplicate on. Constraining them would stop a user filing two different
// hand-typed requests.
func TestMediaRequestRepo_EmptyProviderIDIsNotDeduplicated(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "free")

	require.NoError(t, repo.Create(ctx, newTestRequest("req-1", "", mediarequest.StatusPending, uid, pid)))
	require.NoError(t, repo.Create(ctx, newTestRequest("req-2", "", mediarequest.StatusPending, uid, pid)),
		"free-text requests have no identity to deduplicate on")
}

// Requests created in the same burst - a client retry, a seeded batch - share
// their created_at to the millisecond. Ordering by that column alone leaves
// their relative order up to the planner, so a row can show up on two pages or
// on none at all while the operator moderates the queue. The id tiebreaker is
// what makes the order total; this walks two pages of a tied set and pins that
// every request appears exactly once.
func TestMediaRequestRepo_PaginationIsStableOnTiedTimestamps(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "tie")

	tied := time.Now().UTC().Truncate(time.Millisecond)
	ids := []string{"req-a", "req-b", "req-c", "req-d"}
	for i, id := range ids {
		req := newTestRequest(id, fmt.Sprintf("tmdb-%d", i), mediarequest.StatusPending, uid, pid)
		req.CreatedAt = tied
		req.UpdatedAt = tied
		require.NoError(t, repo.Create(ctx, req))
	}

	var paged []string
	for offset := 0; offset < len(ids); offset += 2 {
		page, err := repo.ListByProfile(ctx, string(pid), 2, offset)
		require.NoError(t, err)
		for _, r := range page {
			paged = append(paged, r.ID)
		}
	}
	// Asserting the EXACT order, not just the set: with every created_at equal,
	// a plain "ORDER BY created_at DESC" lets the planner hand back insertion
	// order, which on this small a table it happily does - so a set-equality
	// assertion passes with or without the tiebreaker and proves nothing. Only
	// "id DESC" makes the order total, and only descending ids show it.
	assert.Equal(t, []string{"req-d", "req-c", "req-b", "req-a"}, paged,
		"tied timestamps must fall back to the id tiebreaker, giving one total order")
}

// Update had NO test at all, and its SET list puts three text-ish columns
// side by side: status, admin_note, answered_by. Swap two positional
// arguments and the write succeeds - the operator's handwritten note is
// stored as the answering profile, or the status becomes the note. The
// requester then reads a moderation answer that says something nobody wrote.
//
// Distinct non-zero values everywhere, so no pair can hide a swap.
func TestMediaRequestRepo_Update_EveryColumnRoundTripsToItsOwnField(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	repo, uid, pid := seedRequestOwner(t, db, "-rt")
	ctx := context.Background()
	req := newTestRequest("req-rt", "770001", mediarequest.StatusPending, uid, pid)
	require.NoError(t, repo.Create(ctx, req))

	year := 2019
	answeredAt := time.Now().UTC().Truncate(time.Millisecond)
	req.MediaType = mediarequest.MediaTypeTV
	req.Provider = "imdb"
	req.ProviderID = "tt7654321"
	req.Title = "Some Series"
	req.Year = &year
	req.PosterURL = "https://example.invalid/poster.jpg"
	req.Status = mediarequest.StatusRejected
	req.AdminNote = "already in the library"
	req.AnsweredBy = pid
	req.AnsweredAt = &answeredAt
	req.UpdatedAt = answeredAt
	require.NoError(t, repo.Update(ctx, req))

	got, err := repo.GetByID(ctx, "req-rt")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, mediarequest.MediaTypeTV, got.MediaType)
	assert.Equal(t, "imdb", got.Provider)
	assert.Equal(t, "tt7654321", got.ProviderID)
	assert.Equal(t, "Some Series", got.Title)
	require.NotNil(t, got.Year)
	assert.Equal(t, 2019, *got.Year)
	assert.Equal(t, "https://example.invalid/poster.jpg", got.PosterURL)
	// The three adjacent columns this test exists for.
	assert.Equal(t, mediarequest.StatusRejected, got.Status)
	assert.Equal(t, "already in the library", got.AdminNote)
	assert.Equal(t, pid, got.AnsweredBy)
	require.NotNil(t, got.AnsweredAt)
}

// Answering a request that is no longer there must SAY so.
//
// Update threw its result away, so an UPDATE that matched nothing returned
// nil - and the service above it read that as "saved", then published
// RequestAnswered. The requester got told their request was approved while
// the decision was never written anywhere. The window is narrow (the service
// reads the row immediately before), but the whole point of this repository's
// RowsAffected discipline is that "narrow" is not "impossible": every other
// mutation here already reports a no-op as ErrNotFound.
func TestMediaRequestRepo_UpdateOnAVanishedRowIsNotASuccess(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	repo, userID, profileID := seedRequestOwner(t, db, "upd-gone")

	req := newTestRequest("req-gone-1", "tt-gone-1", mediarequest.StatusPending, userID, profileID)
	require.NoError(t, repo.Create(context.Background(), req))
	require.NoError(t, repo.Delete(context.Background(), req.ID))

	req.Status = mediarequest.StatusApproved
	err := repo.Update(context.Background(), req)

	require.ErrorIs(t, err, mediarequest.ErrNotFound,
		"an update that touched no row must not be reported as saved")
}

// The operator's queue: newest first, one status filter or all of them, and
// the "open request" probe the duplicate guard's index has to agree with.
func TestMediaRequestRepo_ListAllAndHasOpenRequest(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "list")

	pending := newTestRequest("req-p", "100", mediarequest.StatusPending, uid, pid)
	pending.CreatedAt = pending.CreatedAt.Add(-2 * time.Hour)
	rejected := newTestRequest("req-r", "200", mediarequest.StatusRejected, uid, pid)
	rejected.CreatedAt = rejected.CreatedAt.Add(-time.Hour)
	approved := newTestRequest("req-a", "300", mediarequest.StatusApproved, uid, pid)
	for _, r := range []*mediarequest.Request{pending, rejected, approved} {
		require.NoError(t, repo.Create(ctx, r))
	}

	all, err := repo.ListAll(ctx, nil, 10, 0)
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, []string{"req-a", "req-r", "req-p"}, []string{all[0].ID, all[1].ID, all[2].ID}, "newest first")

	open, err := repo.ListAll(ctx, []mediarequest.Status{mediarequest.StatusPending, mediarequest.StatusApproved}, 10, 0)
	require.NoError(t, err)
	require.Len(t, open, 2)
	assert.Equal(t, "req-a", open[0].ID)
	assert.Equal(t, "req-p", open[1].ID)

	page, err := repo.ListAll(ctx, nil, 1, 1)
	require.NoError(t, err)
	require.Len(t, page, 1)
	assert.Equal(t, "req-r", page[0].ID, "offset walks the same order")

	for providerID, want := range map[string]bool{"100": true, "300": true, "200": false, "999": false} {
		got, probeErr := repo.HasOpenRequest(ctx, string(pid), mediarequest.MediaTypeMovie, providerID)
		require.NoError(t, probeErr)
		assert.Equal(t, want, got, "provider %s", providerID)
	}
	got, err := repo.HasOpenRequest(ctx, string(pid), mediarequest.MediaTypeTV, "100")
	require.NoError(t, err)
	assert.False(t, got, "the same provider id under another media type is a different title")
}

// What is open for a title, whoever asked: the status alone, approved first
// when two profiles asked, and nothing for an answered-no or arrived request,
// another provider or another media type.
func TestMediaRequestRepo_OpenByProviderIDs(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "open1")
	_, uid2, pid2 := seedRequestOwner(t, db, "open2")

	imdb := newTestRequest("req-imdb", "600", mediarequest.StatusPending, uid, pid)
	imdb.Provider = "imdb"
	series := newTestRequest("req-tv", "700", mediarequest.StatusPending, uid, pid)
	series.MediaType = mediarequest.MediaTypeTV
	for _, r := range []*mediarequest.Request{
		newTestRequest("req-p", "100", mediarequest.StatusPending, uid, pid),
		newTestRequest("req-both-p", "200", mediarequest.StatusPending, uid, pid),
		newTestRequest("req-both-a", "200", mediarequest.StatusApproved, uid2, pid2),
		newTestRequest("req-l", "300", mediarequest.StatusLater, uid2, pid2),
		newTestRequest("req-r", "400", mediarequest.StatusRejected, uid, pid),
		newTestRequest("req-v", "500", mediarequest.StatusAvailable, uid, pid),
		imdb, series,
	} {
		require.NoError(t, repo.Create(ctx, r))
	}

	got, err := repo.OpenByProviderIDs(ctx, mediarequest.MediaTypeMovie, "tmdb", []string{"100", "200", "300", "400", "500", "600", "700", "999"})
	require.NoError(t, err)
	assert.Equal(t, map[string]mediarequest.Status{
		"100": mediarequest.StatusPending,
		"200": mediarequest.StatusApproved,
		"300": mediarequest.StatusLater,
	}, got)

	empty, err := repo.OpenByProviderIDs(ctx, mediarequest.MediaTypeMovie, "tmdb", nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

// The profile's own request for a film that arrived (the row the unique
// index refuses a second one for) is reopened in place; an open request of
// anyone refuses; another profile's available request leaves room for a row.
func TestMediaRequestRepo_CreateOrReopenApproved(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "reopen1")
	_, uid2, pid2 := seedRequestOwner(t, db, "reopen2")
	approved := func(id, providerID string, u shared.UserID, p shared.ProfileID) *mediarequest.Request {
		r := newTestRequest(id, providerID, mediarequest.StatusPending, u, p)
		require.NoError(t, r.Answer(mediarequest.StatusApproved, "", p))
		return r
	}

	old := newTestRequest("req-old", "42", mediarequest.StatusApproved, uid, pid)
	old.AdminNote = "on its way"
	require.NoError(t, repo.Create(ctx, old))
	require.NoError(t, repo.SetOutcome(ctx, "req-old", mediarequest.Outcome{AutomationName: "forwarder", StatusCode: 201, SentAt: time.Now()}))
	moved, err := repo.MarkAvailable(ctx, "req-old", "mi-gone", time.Now())
	require.NoError(t, err)
	require.True(t, moved)

	// The plain insert is what the index refuses: the reason for the reopen.
	require.ErrorIs(t, repo.Create(ctx, approved("req-blocked", "42", uid, pid)), mediarequest.ErrDuplicate)
	open, err := repo.OpenByProviderIDs(ctx, mediarequest.MediaTypeMovie, "tmdb", []string{"42"})
	require.NoError(t, err)
	require.Empty(t, open, "an available request is not open")

	stored, err := repo.CreateOrReopenApproved(ctx, approved("req-new", "42", uid, pid))
	require.NoError(t, err)
	assert.Equal(t, "req-old", stored.ID, "the earlier request carries the new ask")
	got, err := repo.GetByID(ctx, "req-old")
	require.NoError(t, err)
	assert.Equal(t, mediarequest.StatusApproved, got.Status)
	assert.Equal(t, pid, got.AnsweredBy)
	require.NotNil(t, got.AnsweredAt)
	assert.WithinDuration(t, time.Now(), *got.AnsweredAt, time.Minute)
	assert.Nil(t, got.AvailableAt)
	assert.Empty(t, got.MediaItemID)
	assert.Empty(t, got.AdminNote)
	assert.Equal(t, "forwarder", got.AutomationName, "the last send stays until the next one replaces it")
	_, err = repo.GetByID(ctx, "req-new")
	require.ErrorIs(t, err, mediarequest.ErrNotFound, "no second row")

	// Open again: nobody stores another, the owner included.
	_, err = repo.CreateOrReopenApproved(ctx, approved("req-again", "42", uid, pid))
	require.ErrorIs(t, err, mediarequest.ErrDuplicate)
	_, err = repo.CreateOrReopenApproved(ctx, approved("req-theirs", "42", uid2, pid2))
	require.ErrorIs(t, err, mediarequest.ErrDuplicate)

	// Another profile's available request is not this profile's to reopen.
	require.NoError(t, repo.Create(ctx, newTestRequest("req-other-arrived", "43", mediarequest.StatusAvailable, uid2, pid2)))
	stored, err = repo.CreateOrReopenApproved(ctx, approved("req-fresh", "43", uid, pid))
	require.NoError(t, err)
	assert.Equal(t, "req-fresh", stored.ID)
	theirs, err := repo.GetByID(ctx, "req-other-arrived")
	require.NoError(t, err)
	assert.Equal(t, mediarequest.StatusAvailable, theirs.Status)
}

// Several operators ask for one film at the same moment, each from a profile
// of its own: the unique index, per profile, would let every insert through.
// One request is stored, the others read a duplicate.
func TestMediaRequestRepo_CreateOrReopenApproved_OneWinnerAcrossProfiles(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	const operators = 6
	var repo *postgres.MediaRequestRepository
	reqs := make([]*mediarequest.Request, operators)
	for i := range reqs {
		r, uid, pid := seedRequestOwner(t, db, "race"+strconv.Itoa(i))
		repo = r
		reqs[i] = newTestRequest("req-race-"+strconv.Itoa(i), "77", mediarequest.StatusPending, uid, pid)
		require.NoError(t, reqs[i].Answer(mediarequest.StatusApproved, "", pid))
	}

	errs := make([]error, operators)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range reqs {
		wg.Go(func() {
			<-start
			_, errs[i] = repo.CreateOrReopenApproved(ctx, reqs[i])
		})
	}
	close(start)
	wg.Wait()

	stored, dupes := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			stored++
		case errors.Is(err, mediarequest.ErrDuplicate):
			dupes++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, 1, stored, "one request stored")
	assert.Equal(t, operators-1, dupes)
	var rows int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM media_requests WHERE provider_id = '77'`).Scan(&rows))
	assert.Equal(t, 1, rows)
}

// Access policy: a global default in server_config (absent = enabled), and
// per-user overrides that win over it until cleared.
func TestMediaRequestAccessRepo(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	_, uid, _ := seedRequestOwner(t, db, "acc")
	repo := postgres.NewMediaRequestAccessRepository(db)

	enabled, err := repo.GlobalDefault(ctx)
	require.NoError(t, err)
	assert.True(t, enabled, "the migration seeds requests as enabled for everyone")

	require.NoError(t, repo.SetGlobalDefault(ctx, false))
	enabled, err = repo.GlobalDefault(ctx)
	require.NoError(t, err)
	assert.False(t, enabled)

	_, found, err := repo.Override(ctx, string(uid))
	require.NoError(t, err)
	assert.False(t, found, "no override row = fall back to the default")

	require.NoError(t, repo.SetOverride(ctx, string(uid), true))
	on, found, err := repo.Override(ctx, string(uid))
	require.NoError(t, err)
	assert.True(t, found)
	assert.True(t, on)
	require.NoError(t, repo.SetOverride(ctx, string(uid), false), "upsert flips the same row")
	on, _, _ = repo.Override(ctx, string(uid))
	assert.False(t, on)

	overrides, err := repo.ListOverrides(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{string(uid): false}, overrides)

	require.NoError(t, repo.ClearOverride(ctx, string(uid)))
	_, found, err = repo.Override(ctx, string(uid))
	require.NoError(t, err)
	assert.False(t, found)
	require.NoError(t, repo.ClearOverride(ctx, string(uid)), "clearing twice is a no-op")

	// Deleting the user takes its override with it (FK cascade), never a
	// dangling row for an id that no longer logs in.
	require.NoError(t, repo.SetOverride(ctx, string(uid), true))
	_, err = db.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, string(uid))
	require.NoError(t, err)
	overrides, err = repo.ListOverrides(ctx)
	require.NoError(t, err)
	assert.Empty(t, overrides)
}
