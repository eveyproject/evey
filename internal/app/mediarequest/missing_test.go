package mediarequest_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	mrfakes "github.com/eveyproject/evey/internal/domain/mediarequest/fakes"
	"github.com/eveyproject/evey/internal/domain/metadata"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// --- fakes ---

type fakeHeld map[string]string

func (f fakeHeld) FindByProviderIDs(_ context.Context, _ string, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if id, ok := f[k]; ok {
			out[k] = id
		}
	}
	return out, nil
}

type fakeParts map[int]library.CollectionPart

func (f fakeParts) PartsByTmdbIDs(_ context.Context, ids []int) (map[int]library.CollectionPart, error) {
	out := map[int]library.CollectionPart{}
	for _, id := range ids {
		if p, ok := f[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

// fakeSource is the catalog source: it knows the ids it holds and says of
// any other that it does not exist.
type fakeSource struct {
	name  string
	known map[string]metadata.MetadataResult
	// Lookups run a few at a time: asked is in no set order.
	mu    sync.Mutex
	asked []string
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Search(context.Context, string, *int, string) ([]metadata.MetadataResult, error) {
	return nil, nil
}
func (f *fakeSource) GetByProviderID(_ context.Context, id, _ string) (*metadata.MetadataResult, error) {
	f.mu.Lock()
	f.asked = append(f.asked, id)
	f.mu.Unlock()
	if r, ok := f.known[id]; ok {
		return &r, nil
	}
	return nil, shared.ErrNotFound
}

type fakeAutomations struct {
	n      int
	userID string
}

func (f *fakeAutomations) CountForApprovedRequest(_ context.Context, _ mediarequest.MediaType, userID string) (int, error) {
	f.userID = userID
	return f.n, nil
}

type missingFixture struct {
	svc    *appmediarequest.Service
	repo   *mrfakes.FakeRepository
	bus    *fakeBus
	source *fakeSource
	autos  *fakeAutomations
}

// The fixture: film 11 is in the stored catalog, 12 only at the source, 13
// is held by the library, 14 has an approved request of another profile, 99
// is known nowhere.
func newMissingFixture(t *testing.T) *missingFixture {
	t.Helper()
	released := time.Date(1999, time.March, 31, 0, 0, 0, 0, time.UTC)
	year := 2003
	f := &missingFixture{repo: mrfakes.NewFakeRepository(), bus: &fakeBus{}, autos: &fakeAutomations{n: 2}}
	f.source = &fakeSource{name: "tmdb", known: map[string]metadata.MetadataResult{
		"12": {Title: "Second Film", Year: &year, Artwork: []metadata.ArtworkResult{{URL: "https://image.tmdb.org/t/p/w500/second.jpg"}}},
	}}
	parts := fakeParts{
		11: {TmdbID: 11, Title: "First Film", ReleaseDate: &released, PosterURL: "https://image.tmdb.org/t/p/w500/first.jpg"},
		13: {TmdbID: 13, Title: "Held Film", ReleaseDate: &released},
		14: {TmdbID: 14, Title: "Asked Film", ReleaseDate: &released},
	}
	// Requests are disabled for everyone: the administrator's own are not
	// subject to that rule.
	f.svc = appmediarequest.NewService(f.repo, mrfakes.NewFakeAccess(false), []metadata.MetadataProvider{f.source}, f.bus).
		WithLibraryLookup(fakeHeld{"tmdb:13": "mi-13"}).
		WithPartLookup(parts).
		WithApprovedAutomations(f.autos)
	other, err := mediarequest.NewRequest("req-other", "prf-other", "usr-other", mediarequest.MediaTypeMovie, "Asked Film",
		mediarequest.WithProvider("tmdb", "14"))
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Answer(mediarequest.StatusApproved, "", "prf-admin"); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.Create(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	f.repo.Created = nil
	return f
}

func movies(ids ...int) []appmediarequest.MissingItem {
	out := make([]appmediarequest.MissingItem, len(ids))
	for i, id := range ids {
		out[i] = appmediarequest.MissingItem{MediaType: mediarequest.MediaTypeMovie, TmdbID: id}
	}
	return out
}

// --- tests ---

func TestPreviewMissing_ResolvesEachItemFromServerDataAndWritesNothing(t *testing.T) {
	f := newMissingFixture(t)
	got, matching, err := f.svc.PreviewMissing(context.Background(), "usr-admin", movies(11, 12, 13, 14, 99, 11))
	if err != nil {
		t.Fatalf("PreviewMissing: %v", err)
	}
	if matching != 2 || f.autos.userID != "usr-admin" {
		t.Errorf("matching = %d for user %q, want 2 for usr-admin", matching, f.autos.userID)
	}
	want := []struct {
		id    int
		title string
		year  int
		state appmediarequest.MissingState
	}{
		{11, "First Film", 1999, appmediarequest.MissingOK},
		{12, "Second Film", 2003, appmediarequest.MissingOK},
		{13, "Held Film", 1999, appmediarequest.MissingInLibrary},
		{14, "Asked Film", 1999, appmediarequest.MissingAlreadyRequested},
		{99, "", 0, appmediarequest.MissingUnknown},
	}
	if len(got) != len(want) {
		t.Fatalf("%d previews, want %d (the repeated id counted once)", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.TmdbID != w.id || g.Title != w.title || g.Year != w.year || g.State != w.state {
			t.Errorf("preview %d = %+v, want %+v", i, g, w)
		}
	}
	if got[0].PosterURL != "https://image.tmdb.org/t/p/w500/first.jpg" || got[1].PosterURL != "https://image.tmdb.org/t/p/w500/second.jpg" {
		t.Errorf("posters = %q, %q", got[0].PosterURL, got[1].PosterURL)
	}
	// The stored catalog answers first: the source is asked only for what
	// it does not hold.
	slices.Sort(f.source.asked)
	if len(f.source.asked) != 2 || f.source.asked[0] != "12" || f.source.asked[1] != "99" {
		t.Errorf("source asked for %v, want [12 99]", f.source.asked)
	}
	if len(f.repo.Created) != 0 || len(f.bus.published) != 0 {
		t.Error("a preview wrote a request or published an event")
	}
}

func TestCreateApproved_CreatesApprovedRequestsAndSkipsTheRest(t *testing.T) {
	f := newMissingFixture(t)
	out, err := f.svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11, 12, 13, 14, 99))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Requested) != 2 || out.Requested[0].TmdbID != 11 || out.Requested[1].TmdbID != 12 || len(out.Failed) != 0 {
		t.Fatalf("outcome = %+v", out)
	}
	reasons := map[int]appmediarequest.MissingState{}
	for _, s := range out.Skipped {
		reasons[s.TmdbID] = s.Reason
	}
	if len(reasons) != 3 || reasons[13] != appmediarequest.MissingInLibrary ||
		reasons[14] != appmediarequest.MissingAlreadyRequested || reasons[99] != appmediarequest.MissingUnknown {
		t.Errorf("skipped = %+v", out.Skipped)
	}

	if len(f.repo.Created) != 2 || len(f.repo.Updated) != 0 {
		t.Fatalf("%d creates, %d updates: want one write per request", len(f.repo.Created), len(f.repo.Updated))
	}
	first := f.repo.Created[0]
	if first.ID != out.Requested[0].RequestID || first.Status != mediarequest.StatusApproved ||
		first.ProfileID != "prf-admin" || first.UserID != "usr-admin" || first.AnsweredBy != "prf-admin" || first.AnsweredAt == nil ||
		first.Provider != "tmdb" || first.ProviderID != "11" || first.Title != "First Film" ||
		first.Year == nil || *first.Year != 1999 || first.ReleaseDate == nil {
		t.Errorf("stored request = %+v", first)
	}

	// One answered event per request, approved and quiet, and no "new
	// request" event: nothing waits for an operator.
	if len(f.bus.published) != 2 {
		t.Fatalf("%d events, want 2", len(f.bus.published))
	}
	for i, ev := range f.bus.published {
		a, ok := ev.(mediarequest.RequestAnswered)
		if !ok {
			t.Fatalf("event %d = %T, want RequestAnswered", i, ev)
		}
		if a.RequestID != out.Requested[i].RequestID || a.Status != mediarequest.StatusApproved || !a.Quiet || a.ProfileID != "prf-admin" {
			t.Errorf("event %d = %+v", i, a)
		}
	}
}

func TestCreateApproved_OneFailureLeavesTheOthers(t *testing.T) {
	f := newMissingFixture(t)
	f.repo.CreateErr = func(r *mediarequest.Request) error {
		if r.ProviderID == "11" {
			return errors.New("connection reset")
		}
		return nil
	}
	out, err := f.svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11, 12))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Failed) != 1 || out.Failed[0].TmdbID != 11 || out.Failed[0].Message == "" {
		t.Errorf("failed = %+v", out.Failed)
	}
	if len(out.Requested) != 1 || out.Requested[0].TmdbID != 12 {
		t.Errorf("requested = %+v", out.Requested)
	}
	if len(f.bus.published) != 1 {
		t.Errorf("%d events, want 1: a request that was not stored announces nothing", len(f.bus.published))
	}
}

// Two administrators, or a double click: the loser of the unique index reads
// "already requested", like a request that was there from the start.
func TestCreateApproved_AUniqueIndexRaceIsAlreadyRequested(t *testing.T) {
	f := newMissingFixture(t)
	f.repo.CreateErr = func(*mediarequest.Request) error { return mediarequest.ErrDuplicate }
	out, err := f.svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Skipped) != 1 || out.Skipped[0].Reason != appmediarequest.MissingAlreadyRequested || len(out.Failed) != 0 || len(out.Requested) != 0 {
		t.Errorf("outcome = %+v", out)
	}
	if len(f.bus.published) != 0 {
		t.Error("an event was published for a request that was not created")
	}
}

func TestCreateApproved_ASecondCallFindsTheFirst(t *testing.T) {
	f := newMissingFixture(t)
	if _, err := f.svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11)); err != nil {
		t.Fatal(err)
	}
	out, err := f.svc.CreateApproved(context.Background(), "prf-admin-2", "usr-admin-2", movies(11))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Requested) != 0 || len(out.Skipped) != 1 || out.Skipped[0].Reason != appmediarequest.MissingAlreadyRequested {
		t.Errorf("outcome = %+v", out)
	}
}

func TestMissing_RefusesSeriesAndMalformedLists(t *testing.T) {
	f := newMissingFixture(t)
	tv := []appmediarequest.MissingItem{{MediaType: mediarequest.MediaTypeMovie, TmdbID: 11}, {MediaType: mediarequest.MediaTypeTV, TmdbID: 1399}}
	cases := []struct {
		name  string
		items []appmediarequest.MissingItem
		want  error
	}{
		{"a series", tv, appmediarequest.ErrMissingUnsupportedType},
		{"no item", nil, appmediarequest.ErrMissingInvalidItems},
		{"too many", movies(make([]int, appmediarequest.MaxMissingItems+1)...), appmediarequest.ErrMissingInvalidItems},
		{"no id", movies(0), appmediarequest.ErrMissingInvalidItems},
		{"music", []appmediarequest.MissingItem{{MediaType: mediarequest.MediaTypeMusic, TmdbID: 1}}, appmediarequest.ErrMissingInvalidItems},
	}
	for _, c := range cases {
		if _, err := f.svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", c.items); !errors.Is(err, c.want) {
			t.Errorf("create, %s: err = %v, want %v", c.name, err, c.want)
		}
		if _, _, err := f.svc.PreviewMissing(context.Background(), "usr-admin", c.items); !errors.Is(err, c.want) {
			t.Errorf("preview, %s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if len(f.repo.Created) != 0 {
		t.Error("a refused call stored a request: the film beside the series must not go through")
	}
}

func TestOpenFilmRequests_ReportsOpenOnesOnly(t *testing.T) {
	f := newMissingFixture(t)
	rejected, _ := mediarequest.NewRequest("req-no", "prf-x", "usr-x", mediarequest.MediaTypeMovie, "Refused", mediarequest.WithProvider("tmdb", "15"))
	_ = rejected.Answer(mediarequest.StatusRejected, "", "prf-admin")
	_ = f.repo.Create(context.Background(), rejected)
	pending, _ := mediarequest.NewRequest("req-wait", "prf-x", "usr-x", mediarequest.MediaTypeMovie, "Waiting", mediarequest.WithProvider("tmdb", "16"))
	_ = f.repo.Create(context.Background(), pending)

	got, err := f.svc.OpenFilmRequests(context.Background(), []int{11, 14, 15, 16})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[14] != mediarequest.StatusApproved || got[16] != mediarequest.StatusPending {
		t.Errorf("open = %v", got)
	}
}
