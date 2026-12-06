package automation

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/eveyproject/evey/internal/domain/automation"
)

// ctxRepo answers like a database: a cancelled context reads nothing.
type ctxRepo struct{ automation.Repository }

func (r ctxRepo) List(ctx context.Context) ([]*automation.Automation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r.Repository.List(ctx)
}

// The bus hands out the events it still holds when it stops under a context
// it has already cancelled. Such an event is queued all the same.
func TestHandleEvent_AnEventDeliveredWhileTheBusStopsIsStillQueued(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/api/v3/movie", BodyTemplate: `{"x":1}`, ConfirmedIP: "192.168.50.10"})
	h.svc.repo = ctxRepo{h.svc.repo}

	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	h.svc.handleEvent(stopped, scanCompleted{LibraryID: "lib"})
	h.svc.Wait()

	if hits.Load() != 1 {
		t.Fatalf("the tool received %d requests, want 1", hits.Load())
	}
}
