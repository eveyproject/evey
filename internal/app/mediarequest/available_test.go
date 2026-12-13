package mediarequest_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	mrfakes "github.com/eveyproject/evey/internal/domain/mediarequest/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// heldLookup answers the provider keys the library holds, per media type.
type heldLookup struct {
	held  map[string]map[string]string
	asked map[string][]string
	err   error
}

func (h *heldLookup) FindByProviderIDs(_ context.Context, mediaType string, keys []string) (map[string]string, error) {
	if h.asked == nil {
		h.asked = map[string][]string{}
	}
	h.asked[mediaType] = append(h.asked[mediaType], keys...)
	if h.err != nil {
		return nil, h.err
	}
	out := map[string]string{}
	for _, k := range keys {
		if id, ok := h.held[mediaType][k]; ok {
			out[k] = id
		}
	}
	return out, nil
}

// followUp marks a request available once, as the repository does.
type followUp struct {
	mu        sync.Mutex
	repo      *mrfakes.FakeRepository
	available map[string]string
	err       error
}

func (f *followUp) SetOutcome(context.Context, string, mediarequest.Outcome) error { return nil }

func (f *followUp) MarkAvailable(ctx context.Context, requestID, mediaItemID string, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	r, err := f.repo.GetByID(ctx, requestID)
	if err != nil || !slices.Contains(mediarequest.OpenStatuses, r.Status) {
		return false, nil
	}
	r.Status = mediarequest.StatusAvailable
	f.available[requestID] = mediaItemID
	return true, f.repo.Update(ctx, r)
}

func seed(t *testing.T, repo *mrfakes.FakeRepository, id string, mt mediarequest.MediaType, provider, providerID string, st mediarequest.Status) {
	t.Helper()
	now := time.Now()
	if err := repo.Create(context.Background(), &mediarequest.Request{ID: id, ProfileID: shared.ProfileID("prf-" + id), UserID: "usr-1", MediaType: mt,
		Provider: provider, ProviderID: providerID, Title: id, Status: st, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

func sweepFixture(t *testing.T) (*appmediarequest.Service, *mrfakes.FakeRepository, *heldLookup, *followUp, *fakeBus) {
	t.Helper()
	repo := mrfakes.NewFakeRepository()
	bus := &fakeBus{}
	lookup := &heldLookup{held: map[string]map[string]string{
		"movie": {"tmdb:10378": "itm-bbb"},
		"tv":    {"tmdb:1437": "itm-firefly"},
	}}
	fu := &followUp{repo: repo, available: map[string]string{}}
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(true), nil, bus).WithLibraryLookup(lookup).WithFollowUp(fu)
	return svc, repo, lookup, fu, bus
}

// An open request whose provider id the library now holds becomes available,
// once, and its event is published; a title matched by name only, a closed
// request or another type's id are left alone.
func TestSweepAvailable_MatchesOpenRequestsByProviderID(t *testing.T) {
	svc, repo, lookup, fu, bus := sweepFixture(t)
	seed(t, repo, "bbb", mediarequest.MediaTypeMovie, "tmdb", "10378", mediarequest.StatusApproved)
	seed(t, repo, "firefly", mediarequest.MediaTypeTV, "tmdb", "1437", mediarequest.StatusPending)
	seed(t, repo, "later", mediarequest.MediaTypeMovie, "tmdb", "10378", mediarequest.StatusLater)
	seed(t, repo, "rejected", mediarequest.MediaTypeMovie, "tmdb", "10378", mediarequest.StatusRejected)
	seed(t, repo, "missing", mediarequest.MediaTypeMovie, "tmdb", "999", mediarequest.StatusApproved)
	seed(t, repo, "wrongtype", mediarequest.MediaTypeTV, "tmdb", "10378", mediarequest.StatusApproved)
	seed(t, repo, "music", mediarequest.MediaTypeMusic, "musicbrainz", "a1a1a1a1-0000-4000-8000-000000000001", mediarequest.StatusApproved)
	seed(t, repo, "noid", mediarequest.MediaTypeMovie, "", "", mediarequest.StatusApproved)

	n, err := svc.SweepAvailable(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("moved %d, %v; want 3", n, err)
	}
	want := map[string]string{"bbb": "itm-bbb", "firefly": "itm-firefly", "later": "itm-bbb"}
	if len(fu.available) != len(want) {
		t.Fatalf("available %v, want %v", fu.available, want)
	}
	for id, item := range want {
		if fu.available[id] != item {
			t.Fatalf("available %v, want %v", fu.available, want)
		}
	}
	var events []string
	for _, e := range bus.published {
		ev, ok := e.(mediarequest.RequestAvailable)
		if !ok {
			t.Fatalf("published %T", e)
		}
		events = append(events, ev.RequestID+"="+ev.MediaItemID)
	}
	slices.Sort(events)
	if !slices.Equal(events, []string{"bbb=itm-bbb", "firefly=itm-firefly", "later=itm-bbb"}) {
		t.Fatalf("events %v", events)
	}
	if !slices.Equal(lookup.asked["music"], []string{"musicbrainz:a1a1a1a1-0000-4000-8000-000000000001"}) {
		t.Fatalf("music asked %v", lookup.asked["music"])
	}

	// A second sweep moves nothing more and publishes nothing more.
	if n, err := svc.SweepAvailable(context.Background()); err != nil || n != 0 || len(bus.published) != 3 {
		t.Fatalf("second sweep moved %d (%v), %d events", n, err, len(bus.published))
	}
}

func TestSweepAvailable_ErrorsStopTheSweep(t *testing.T) {
	svc, repo, lookup, fu, bus := sweepFixture(t)
	seed(t, repo, "bbb", mediarequest.MediaTypeMovie, "tmdb", "10378", mediarequest.StatusApproved)
	lookup.err = errors.New("db down")
	if _, err := svc.SweepAvailable(context.Background()); err == nil {
		t.Fatal("a lookup failure was swallowed")
	}
	lookup.err = nil
	fu.err = errors.New("db down")
	if _, err := svc.SweepAvailable(context.Background()); err == nil {
		t.Fatal("a write failure was swallowed")
	}
	if len(bus.published) != 0 {
		t.Fatalf("published %d events after failures", len(bus.published))
	}
}

func TestSweepAvailable_OffWithoutFollowUpOrLibrary(t *testing.T) {
	repo := mrfakes.NewFakeRepository()
	seed(t, repo, "bbb", mediarequest.MediaTypeMovie, "tmdb", "10378", mediarequest.StatusApproved)
	svc := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(true), nil, &fakeBus{})
	if n, err := svc.SweepAvailable(context.Background()); err != nil || n != 0 {
		t.Fatalf("moved %d, %v", n, err)
	}
}

// An album complete in the library answers its request like a movie: the
// request becomes available once, with one RequestAvailable carrying its
// MusicBrainz id, and an album the library holds only in part stays open.
func TestSweepAvailable_CompleteAlbumBecomesAvailableOnce(t *testing.T) {
	const complete, partial = "f5093c06-23e3-404f-aeaa-40f72885ee3a", "a1a1a1a1-0000-4000-8000-000000000001"
	svc, repo, lookup, fu, bus := sweepFixture(t)
	lookup.held["music"] = map[string]string{"musicbrainz:" + complete: ""}
	seed(t, repo, "album", mediarequest.MediaTypeMusic, "musicbrainz", complete, mediarequest.StatusApproved)
	seed(t, repo, "half", mediarequest.MediaTypeMusic, "musicbrainz", partial, mediarequest.StatusPending)

	for range 2 {
		if _, err := svc.SweepAvailable(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := fu.available["album"]; !ok || len(fu.available) != 1 {
		t.Fatalf("available %v", fu.available)
	}
	if len(bus.published) != 1 {
		t.Fatalf("%d events, want 1", len(bus.published))
	}
	ev := bus.published[0].(mediarequest.RequestAvailable)
	if ev.RequestID != "album" || ev.MediaType != mediarequest.MediaTypeMusic || ev.Provider != "musicbrainz" || ev.ProviderID != complete || ev.MediaItemID != "" {
		t.Fatalf("event %+v", ev)
	}
	if r, _ := repo.GetByID(context.Background(), "half"); r.Status != mediarequest.StatusPending {
		t.Fatalf("a partial album moved the request to %s", r.Status)
	}
}
