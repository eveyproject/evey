package mediarequest_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	mrfakes "github.com/eveyproject/evey/internal/domain/mediarequest/fakes"
	"github.com/eveyproject/evey/internal/domain/metadata"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/eventbus"
)

// The administrator's browser goes away right after the request is stored:
// the approval is still published, on the real bus, which drops what a
// cancelled publisher hands it.
func TestCreateApproved_ACallerGoneAfterTheWriteStillPublishes(t *testing.T) {
	bus := eventbus.New()
	defer bus.Stop()
	got := make(chan shared.Event, 4)
	bus.Subscribe("media.request.answered", func(_ context.Context, e shared.Event) { got <- e })

	repo := mrfakes.NewFakeRepository()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo.CreateErr = func(*mediarequest.Request) error { cancel(); return nil }
	released := time.Now()
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(false), nil, bus).
		WithPartLookup(fakeParts{11: {TmdbID: 11, Title: "First Film", ReleaseDate: &released}, 12: {TmdbID: 12, Title: "Second Film"}})

	out, err := svc.CreateApproved(ctx, "prf-admin", "usr-admin", movies(11, 12))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Requested) != 2 || len(repo.All()) != 2 {
		t.Fatalf("requested %d, stored %d: want 2 and 2, the second item is not left behind", len(out.Requested), len(repo.All()))
	}
	for i := range 2 {
		select {
		case e := <-got:
			if a, ok := e.(mediarequest.RequestAnswered); !ok || a.Status != mediarequest.StatusApproved || !a.Quiet {
				t.Errorf("event %d = %+v", i, e)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("event %d never delivered: the request is stored and no automation forwards it", i)
		}
	}
}

// gaugedSource counts the lookups and how many run at once.
type gaugedSource struct {
	mu       sync.Mutex
	asked    []string
	inFlight int
	peak     int
	hold     time.Duration
	answer   func(ctx context.Context, id string) (*metadata.MetadataResult, error)
}

func (s *gaugedSource) Name() string { return "tmdb" }
func (s *gaugedSource) Search(context.Context, string, *int, string) ([]metadata.MetadataResult, error) {
	return nil, nil
}

func (s *gaugedSource) GetByProviderID(ctx context.Context, id, _ string) (*metadata.MetadataResult, error) {
	s.mu.Lock()
	s.asked = append(s.asked, id)
	s.inFlight++
	s.peak = max(s.peak, s.inFlight)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inFlight--
		s.mu.Unlock()
	}()
	time.Sleep(s.hold)
	return s.answer(ctx, id)
}

// A held title and one already asked need no name to be refused: the source
// is asked for neither, even when the stored catalog does not know them.
func TestPreviewMissing_AsksTheSourceOnlyForWhatCouldBeRequested(t *testing.T) {
	src := &gaugedSource{answer: func(context.Context, string) (*metadata.MetadataResult, error) {
		return &metadata.MetadataResult{Title: "From the source"}, nil
	}}
	repo := mrfakes.NewFakeRepository()
	asked, _ := mediarequest.NewRequest("req-other", "prf-other", "usr-other", mediarequest.MediaTypeMovie, "Asked", mediarequest.WithProvider("tmdb", "22"))
	if err := repo.Create(context.Background(), asked); err != nil {
		t.Fatal(err)
	}
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(false), []metadata.MetadataProvider{src}, &fakeBus{}).
		WithLibraryLookup(fakeHeld{"tmdb:21": "mi-21"}).
		WithPartLookup(fakeParts{23: {TmdbID: 23, Title: "Stored"}})

	got, _, err := svc.PreviewMissing(context.Background(), "usr-admin", movies(21, 22, 23, 24))
	if err != nil {
		t.Fatalf("PreviewMissing: %v", err)
	}
	states := []appmediarequest.MissingState{got[0].State, got[1].State, got[2].State, got[3].State}
	want := []appmediarequest.MissingState{appmediarequest.MissingInLibrary, appmediarequest.MissingAlreadyRequested, appmediarequest.MissingOK, appmediarequest.MissingOK}
	for i := range want {
		if states[i] != want[i] {
			t.Errorf("state %d = %q, want %q", i, states[i], want[i])
		}
	}
	if len(src.asked) != 1 || src.asked[0] != "24" {
		t.Errorf("source asked for %v, want [24] alone", src.asked)
	}
}

// Fifty titles the stored catalog does not know: the lookups run a few at a
// time, never one after the other and never all at once.
func TestPreviewMissing_LooksUpAFewAtATime(t *testing.T) {
	src := &gaugedSource{hold: 10 * time.Millisecond, answer: func(context.Context, string) (*metadata.MetadataResult, error) {
		return &metadata.MetadataResult{Title: "From the source"}, nil
	}}
	svc := appmediarequest.NewService(mrfakes.NewFakeRepository(), mrfakes.NewFakeAccess(false), []metadata.MetadataProvider{src}, &fakeBus{}).
		WithPartLookup(fakeParts(map[int]library.CollectionPart{}))
	ids := make([]int, appmediarequest.MaxMissingItems)
	for i := range ids {
		ids[i] = i + 1
	}
	got, _, err := svc.PreviewMissing(context.Background(), "usr-admin", movies(ids...))
	if err != nil {
		t.Fatalf("PreviewMissing: %v", err)
	}
	for _, p := range got {
		if p.State != appmediarequest.MissingOK || p.Title != "From the source" {
			t.Fatalf("preview = %+v", p)
		}
	}
	if len(src.asked) != len(ids) {
		t.Errorf("%d lookups, want %d", len(src.asked), len(ids))
	}
	if src.peak < 2 || src.peak > 8 {
		t.Errorf("%d lookups at once at the peak, want a small bounded number above one", src.peak)
	}
}

var errSourceDown = errors.New("connection refused")

// A source that is down is not a list of ids that exist nowhere: its items
// read lookup_failed, the id the source says it does not have reads unknown.
// Neither is requested, and what the stored catalog knows needs no source.
func TestMissing_ASourceThatIsDownIsNotAnUnknownTitle(t *testing.T) {
	src := &gaugedSource{answer: func(_ context.Context, id string) (*metadata.MetadataResult, error) {
		if id == "99" {
			return nil, fmt.Errorf("tmdb detail request: %w", shared.ErrNotFound)
		}
		return nil, errSourceDown
	}}
	repo, bus := mrfakes.NewFakeRepository(), &fakeBus{}
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(false), []metadata.MetadataProvider{src}, bus).
		WithPartLookup(fakeParts{11: {TmdbID: 11, Title: "First Film"}})

	got, _, err := svc.PreviewMissing(context.Background(), "usr-admin", movies(11, 12, 99))
	if err != nil {
		t.Fatalf("PreviewMissing: %v", err)
	}
	if got[0].State != appmediarequest.MissingOK || got[1].State != appmediarequest.MissingLookupFailed || got[2].State != appmediarequest.MissingUnknown {
		t.Errorf("states = %q, %q, %q, want ok, lookup_failed, unknown", got[0].State, got[1].State, got[2].State)
	}

	out, err := svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11, 12, 99))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Requested) != 1 || out.Requested[0].TmdbID != 11 || len(out.Failed) != 0 {
		t.Fatalf("outcome = %+v, want film 11 requested with the source down", out)
	}
	reasons := map[int]appmediarequest.MissingState{}
	for _, sk := range out.Skipped {
		reasons[sk.TmdbID] = sk.Reason
	}
	if len(reasons) != 2 || reasons[12] != appmediarequest.MissingLookupFailed || reasons[99] != appmediarequest.MissingUnknown {
		t.Errorf("skipped = %+v", out.Skipped)
	}
	for _, id := range src.asked {
		if id == "11" {
			t.Error("the source was asked for a film the stored catalog names")
		}
	}
}

// A source that does not answer holds the preview for the budget, not for
// its own timeouts: the call returns, and what was not named reads
// lookup_failed.
func TestPreviewMissing_IsBoundedWhenTheSourceHangs(t *testing.T) {
	defer appmediarequest.SetMissingLookupBudget(60 * time.Millisecond)()
	release := make(chan struct{})
	defer close(release)
	src := &gaugedSource{answer: func(ctx context.Context, _ string) (*metadata.MetadataResult, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}}
	svc := appmediarequest.NewService(mrfakes.NewFakeRepository(), mrfakes.NewFakeAccess(false), []metadata.MetadataProvider{src}, &fakeBus{}).
		WithPartLookup(fakeParts{11: {TmdbID: 11, Title: "First Film"}})
	ids := make([]int, appmediarequest.MaxMissingItems)
	for i := range ids {
		ids[i] = i + 11
	}
	start := time.Now()
	got, _, err := svc.PreviewMissing(context.Background(), "usr-admin", movies(ids...))
	if err != nil {
		t.Fatalf("PreviewMissing: %v", err)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("the preview took %s with a source that hangs", el)
	}
	if got[0].State != appmediarequest.MissingOK {
		t.Errorf("the film the stored catalog names reads %q", got[0].State)
	}
	for _, p := range got[1:] {
		if p.State != appmediarequest.MissingLookupFailed {
			t.Fatalf("film %d reads %q, want lookup_failed", p.TmdbID, p.State)
		}
	}
}

// arrived stores the profile's request for a film, already available.
func arrived(t *testing.T, repo *mrfakes.FakeRepository, id string, profile shared.ProfileID, tmdbID string) *mediarequest.Request {
	t.Helper()
	r, err := mediarequest.NewRequest(id, profile, "usr-"+string(profile), mediarequest.MediaTypeMovie, "Arrived Film", mediarequest.WithProvider("tmdb", tmdbID))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	r.Status, r.AvailableAt, r.MediaItemID, r.AdminNote = mediarequest.StatusAvailable, &at, "mi-gone", "on its way"
	if err := repo.Create(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	repo.Created = nil
	return r
}

// The film arrived, then was removed from the library: the administrator's
// own available request does not stand in the way. The preview, the gaps and
// the creation agree, and the creation reopens that request.
func TestCreateApproved_ReopensTheOwnRequestOfAFilmThatLeftTheLibrary(t *testing.T) {
	repo, bus := mrfakes.NewFakeRepository(), &fakeBus{}
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(false), nil, bus).
		WithLibraryLookup(fakeHeld{}).
		WithPartLookup(fakeParts{11: {TmdbID: 11, Title: "Arrived Film"}})
	old := arrived(t, repo, "req-old", "prf-admin", "11")

	prev, _, err := svc.PreviewMissing(context.Background(), "usr-admin", movies(11))
	if err != nil || prev[0].State != appmediarequest.MissingOK {
		t.Fatalf("preview = %+v, %v: want ok", prev, err)
	}
	open, err := svc.OpenFilmRequests(context.Background(), []int{11})
	if err != nil || len(open) != 0 {
		t.Fatalf("open = %v, %v: an available request of a film not held is no open request", open, err)
	}

	out, err := svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Requested) != 1 || out.Requested[0].RequestID != "req-old" || len(out.Skipped) != 0 || len(out.Failed) != 0 {
		t.Fatalf("outcome = %+v, want the earlier request reopened", out)
	}
	if len(repo.Created) != 0 || len(repo.All()) != 1 {
		t.Errorf("%d creates, %d rows: want no second row", len(repo.Created), len(repo.All()))
	}
	if old.Status != mediarequest.StatusApproved || old.AnsweredBy != "prf-admin" || old.AnsweredAt == nil ||
		old.AvailableAt != nil || old.MediaItemID != "" || old.AdminNote != "" {
		t.Errorf("reopened request = %+v", old)
	}
	if len(bus.published) != 1 {
		t.Fatalf("%d events, want 1", len(bus.published))
	}
	if a, ok := bus.published[0].(mediarequest.RequestAnswered); !ok || a.RequestID != "req-old" || a.Status != mediarequest.StatusApproved || !a.Quiet {
		t.Errorf("event = %+v", bus.published[0])
	}

	// Asked again while it waits: now it is open.
	again, err := svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11))
	if err != nil || len(again.Skipped) != 1 || again.Skipped[0].Reason != appmediarequest.MissingAlreadyRequested {
		t.Errorf("second call = %+v, %v", again, err)
	}
}

// Still held: the available request stays as it is. Another profile's
// available request is not this profile's to reopen: a new one is created.
func TestCreateApproved_AnAvailableRequestIsReopenedOnlyWhenOwnAndNotHeld(t *testing.T) {
	repo, bus := mrfakes.NewFakeRepository(), &fakeBus{}
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(false), nil, bus).
		WithLibraryLookup(fakeHeld{"tmdb:11": "mi-11"}).
		WithPartLookup(fakeParts{11: {TmdbID: 11, Title: "Held Film"}, 12: {TmdbID: 12, Title: "Other Film"}})
	held := arrived(t, repo, "req-held", "prf-admin", "11")
	theirs := arrived(t, repo, "req-theirs", "prf-other", "12")

	out, err := svc.CreateApproved(context.Background(), "prf-admin", "usr-admin", movies(11, 12))
	if err != nil {
		t.Fatalf("CreateApproved: %v", err)
	}
	if len(out.Skipped) != 1 || out.Skipped[0].TmdbID != 11 || out.Skipped[0].Reason != appmediarequest.MissingInLibrary {
		t.Errorf("skipped = %+v", out.Skipped)
	}
	if len(out.Requested) != 1 || out.Requested[0].TmdbID != 12 || out.Requested[0].RequestID == "req-theirs" {
		t.Errorf("requested = %+v, want a new request for film 12", out.Requested)
	}
	if held.Status != mediarequest.StatusAvailable || theirs.Status != mediarequest.StatusAvailable {
		t.Errorf("statuses = %q, %q: neither request was this call's to reopen", held.Status, theirs.Status)
	}
}
