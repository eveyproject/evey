package automation

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	mrfakes "github.com/eveyproject/evey/internal/domain/mediarequest/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// storedParts is the stored catalog of the test: one saga film.
type storedParts struct{}

func (storedParts) PartsByTmdbIDs(context.Context, []int) (map[int]library.CollectionPart, error) {
	return map[int]library.CollectionPart{603: {TmdbID: 603, Title: "The Matrix"}}, nil
}

// dispatchBus hands every published event to the automation service, the
// request it names readable as it is in the store.
type dispatchBus struct {
	h    *harness
	repo *mrfakes.FakeRepository
}

func (b dispatchBus) Publish(ctx context.Context, ev shared.Event) error {
	for _, r := range b.repo.All() {
		b.h.requests.reqs[r.ID] = r
	}
	b.h.svc.handleEvent(ctx, ev)
	return nil
}
func (dispatchBus) Subscribe(string, func(context.Context, shared.Event)) string { return "" }
func (dispatchBus) Unsubscribe(string)                                           {}

// A request the administrator makes already approved reaches the tool like
// one approved from the moderation queue, quiet as its event is.
func TestDispatch_ARequestCreatedApprovedIsSentToTheTool(t *testing.T) {
	var bodies []map[string]any
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		w.WriteHeader(http.StatusCreated)
	})
	a := h.save(t, SaveInput{Action: automation.ActionHTTP, Method: "POST", URL: "http://public.test/api/v3/movie",
		BodyTemplate: `{"tmdbId":{{tmdb_id}},"title":"{{title}}"}`, Filter: automation.Filter{MediaType: "movie"}})
	repo := mrfakes.NewFakeRepository()
	requests := appmediarequest.NewService(repo, mrfakes.NewFakeAccess(true), nil, dispatchBus{h: h, repo: repo}).
		WithPartLookup(storedParts{})

	out, err := requests.CreateApproved(context.Background(), "prf-admin", "usr-admin",
		[]appmediarequest.MissingItem{{MediaType: mediarequest.MediaTypeMovie, TmdbID: 603}})
	if err != nil || len(out.Requested) != 1 {
		t.Fatalf("CreateApproved: %+v, %v", out, err)
	}
	h.svc.Wait()

	if len(bodies) != 1 || bodies[0]["tmdbId"] != float64(603) || bodies[0]["title"] != "The Matrix" {
		t.Fatalf("sent %v, want one send of film 603", bodies)
	}
	if o := h.requests.outcomes[out.Requested[0].RequestID]; o.AutomationID != a.ID || o.StatusCode != http.StatusCreated {
		t.Fatalf("outcome on the request = %+v", o)
	}
}

func TestCountForApprovedRequest_CountsOnlyWhatAnApprovalWouldReach(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	url := "http://public.test/x"
	h.save(t, SaveInput{Name: "any type", Action: automation.ActionHTTP, Method: "POST", URL: url})
	h.save(t, SaveInput{Name: "movies", Action: automation.ActionHTTP, Method: "POST", URL: url, Filter: automation.Filter{MediaType: "movie"}})
	h.save(t, SaveInput{Name: "series", Action: automation.ActionHTTP, Method: "POST", URL: url, Filter: automation.Filter{MediaType: "tv"}})
	h.save(t, SaveInput{Name: "another user", Action: automation.ActionHTTP, Method: "POST", URL: url, Filter: automation.Filter{UserID: "usr-other"}})
	h.save(t, SaveInput{Name: "another trigger", Trigger: "media.request.created", Action: automation.ActionHTTP, Method: "POST", URL: url})
	off := h.save(t, SaveInput{Name: "disabled", Action: automation.ActionHTTP, Method: "POST", URL: url})
	if _, err := h.svc.SetEnabled(context.Background(), off.ID, false); err != nil {
		t.Fatal(err)
	}

	n, err := h.svc.CountForApprovedRequest(context.Background(), mediarequest.MediaTypeMovie, "usr-admin")
	if err != nil || n != 2 {
		t.Fatalf("count = %d, %v; want 2 (any type, movies)", n, err)
	}
}
