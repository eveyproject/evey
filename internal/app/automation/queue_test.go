package automation

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

// cutAfterProcessing reads the request, counts it as acted on, and closes
// the connection without an answer: the response is lost after the tool
// did the work.
func cutAfterProcessing(hits *atomic.Int32, ids *sync.Map) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		ids.Store(r.Header.Get("X-Evey-Delivery"), true)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}
}

func (h *harness) queue() *memQueue { return h.svc.queue.(*memQueue) }

func (h *harness) last() *automation.Delivery {
	h.repo.mu.Lock()
	defer h.repo.mu.Unlock()
	return h.repo.sent[len(h.repo.sent)-1]
}

func TestQueue_APostThatMayHaveReachedTheToolIsNeverSentTwice(t *testing.T) {
	var hits atomic.Int32
	var ids sync.Map
	h := newHarness(t, cutAfterProcessing(&hits, &ids))
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/api/v3/movie", BodyTemplate: `{"x":1}`, ConfirmedIP: "192.168.50.10"})
	h.svc.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	if hits.Load() != 1 {
		t.Fatalf("the tool received %d requests, want 1", hits.Load())
	}
	d := h.last()
	if d.Outcome != automation.OutcomeUncertain || d.Attempts != 1 {
		t.Fatalf("history %+v", d)
	}
	if st := h.queue().state(d.ID); st != automation.QueueHeld {
		t.Fatalf("queue state %q, want held", st)
	}
	if _, ok := ids.Load(d.ID); !ok {
		t.Fatal("the delivery id was not sent")
	}
	// The administrator resends it explicitly: once, with the same id.
	if err := h.svc.Resend(context.Background(), a.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	h.svc.Wait()
	if hits.Load() != 2 {
		t.Fatalf("resend: %d requests, want 2", hits.Load())
	}
	if err := h.svc.Resend(context.Background(), a.ID, "unknown"); !errors.Is(err, ErrNotResendable) {
		t.Fatalf("unknown send resent: %v", err)
	}
}

func TestQueue_AWebhookCutAfterProcessingIsNotRetried(t *testing.T) {
	var hits atomic.Int32
	var ids sync.Map
	h := newHarness(t, cutAfterProcessing(&hits, &ids))
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionWebhook, URL: "http://public.test/hook", Secret: "s"})
	h.svc.retryDelays = []time.Duration{time.Millisecond}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	if hits.Load() != 1 || h.last().Outcome != automation.OutcomeUncertain {
		t.Fatalf("hits %d, history %+v", hits.Load(), h.last())
	}
}

func TestQueue_AnIdempotentRequestCutAfterProcessingIsRetried(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		}
	})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "PUT",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.svc.retryDelays = []time.Duration{time.Millisecond}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	if hits.Load() != 2 || h.last().Outcome != automation.OutcomeDelivered || h.last().Attempts != 2 {
		t.Fatalf("hits %d, history %+v", hits.Load(), h.last())
	}
}

func TestQueue_APostAnswered500IsHeldNotRetried(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.svc.retryDelays = []time.Duration{time.Millisecond}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	d := h.last()
	if hits.Load() != 1 || d.Outcome != automation.OutcomeFailed || d.StatusCode != 500 || h.queue().state(d.ID) != automation.QueueHeld {
		t.Fatalf("hits %d, history %+v", hits.Load(), d)
	}
}

// A connection that never opened proves nothing left: the POST is retried.
func TestQueue_APostThatNeverConnectedIsRetried(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	target := h.server.Listener.Addr().String()
	var dials atomic.Int32
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		if dials.Add(1) == 1 {
			return nil, errors.New("connect: connection refused")
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}}}
	h.svc.newLanClient = func(ssrf.LanOptions) *http.Client { return client }
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.svc.retryDelays = []time.Duration{time.Millisecond}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	h.svc.Wait()
	if hits.Load() != 1 || h.last().Outcome != automation.OutcomeDelivered || h.last().Attempts != 2 {
		t.Fatalf("hits %d, history %+v", hits.Load(), h.last())
	}
}

// When the queue cannot record the connection, the request is not written.
func TestQueue_AConnectionTheQueueCannotRecordSendsNothing(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	f := &eventFacts{name: "library.scan.completed", payload: map[string]string{}}
	res := h.svc.attempt(context.Background(), a, f, automation.Vars{}, "d-1", func() error { return errors.New("database down") })
	if hits.Load() != 0 || res.err == nil || res.connected {
		t.Fatalf("hits %d, result %+v", hits.Load(), res)
	}
}

func queued(id, automationID, state string) *automation.QueuedSend {
	return &automation.QueuedSend{ID: id, AutomationID: automationID, Event: "library.scan.completed", Payload: "{}",
		Vars: automation.Vars{}, State: state, NextAttemptAt: time.Now(), CreatedAt: time.Now()}
}

// At start: a send claimed but never connected is sent once; one connected
// when the server stopped is held as uncertain for a POST, sent again for an
// idempotent method.
func TestQueue_RecoveryAtStart(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	post := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	put := h.save(t, SaveInput{Name: "put", Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "PUT",
		URL: "http://radarr.lan:7878/y", ConfirmedIP: "192.168.50.10"})
	q := h.queue()
	for _, row := range []*automation.QueuedSend{
		queued("claimed", post.ID, automation.QueueSending),
		queued("connected-post", post.ID, automation.QueueSent),
		queued("connected-put", put.ID, automation.QueueSent),
		queued("waiting", post.ID, automation.QueuePending),
	} {
		state := row.State
		if ok, _ := q.Enqueue(context.Background(), row, 10); !ok {
			t.Fatal("enqueue")
		}
		q.rows[row.ID].State = state
	}
	ctx, cancel := context.WithCancel(t.Context())
	h.svc.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	h.svc.Stop(stopCtx)
	stopCancel()
	cancel()
	if hits.Load() != 3 {
		t.Fatalf("the tool received %d requests, want 3 (claimed, connected PUT, waiting)", hits.Load())
	}
	if st := q.state("connected-post"); st != automation.QueueHeld {
		t.Fatalf("connected POST state %q, want held", st)
	}
	for _, id := range []string{"claimed", "connected-put", "waiting"} {
		if st := q.state(id); st != "" {
			t.Fatalf("%s still queued as %q", id, st)
		}
	}
	uncertain := 0
	for _, d := range h.repo.sent {
		if d.ID == "connected-post" && d.Outcome == automation.OutcomeUncertain {
			uncertain++
		}
	}
	if uncertain != 1 {
		t.Fatalf("history %+v", h.repo.sent)
	}
}

// Stop waits for a send in flight: it is delivered, not cut and resumed.
func TestQueue_StopLetsTheSendInFlightFinish(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusCreated)
	})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.svc.Start(ctx)
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	<-entered
	stopped := make(chan struct{})
	go func() {
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		h.svc.Stop(sctx)
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned with a send in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-stopped
	if hits.Load() != 1 || h.last().Outcome != automation.OutcomeDelivered {
		t.Fatalf("hits %d, history %+v", hits.Load(), h.last())
	}
	if n := len(h.queue().rows); n != 0 {
		t.Fatalf("%d sends left in the queue", n)
	}
}

func TestQueue_AFullQueueDropsAndSaysSo(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	a := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	q := h.queue()
	for i := range maxQueued {
		row := queued("q"+strconv.Itoa(i), a.ID, automation.QueueHeld)
		q.rows[row.ID] = row
	}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	if d := h.last(); d.Error != "dropped: send queue full" || d.Outcome != automation.OutcomeFailed {
		t.Fatalf("history %+v", d)
	}
}

type failingEnqueue struct{ *memQueue }

func (failingEnqueue) Enqueue(context.Context, *automation.QueuedSend, int) (bool, error) {
	return false, errors.New("database unavailable")
}

func TestQueue_AnEnqueueErrorIsNotCalledAFullQueue(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	h.svc.queue = failingEnqueue{h.queue()}
	h.svc.handleEvent(context.Background(), scanCompleted{LibraryID: "lib"})
	if d := h.last(); d.Error != "dropped: the send could not be queued" || d.Outcome != automation.OutcomeFailed {
		t.Fatalf("history %+v", d)
	}
}

// flakyStore fails reading automations, or recovering the queue, while its
// flags are up: the database is unavailable during the restart.
type flakyStore struct {
	*memRepo
	getFails atomic.Bool
}

func (f *flakyStore) Get(ctx context.Context, id string) (*automation.Automation, error) {
	if f.getFails.Load() {
		return nil, errors.New("database unavailable")
	}
	return f.memRepo.Get(ctx, id)
}

type flakyRecover struct {
	*memQueue
	fails atomic.Bool
}

func (f *flakyRecover) Recover(ctx context.Context) ([]*automation.QueuedSend, error) {
	if f.fails.Load() {
		return nil, errors.New("database unavailable")
	}
	return f.memQueue.Recover(ctx)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A send left connected by the previous run whose automation cannot be read
// at start is settled once the read works again, under the same rule: the
// POST is held as uncertain and never sent again, the PUT is sent again.
func TestQueue_ARecoveryThatCannotReadTheAutomationIsResumedNotStuck(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	post := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	put := h.save(t, SaveInput{Name: "put", Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "PUT",
		URL: "http://radarr.lan:7878/y", ConfirmedIP: "192.168.50.10"})
	q := h.queue()
	for _, row := range []*automation.QueuedSend{
		queued("connected-post", post.ID, automation.QueueSent),
		queued("connected-put", put.ID, automation.QueueSent),
	} {
		if ok, _ := q.Enqueue(context.Background(), row, 10); !ok {
			t.Fatal("enqueue")
		}
		q.rows[row.ID].State = automation.QueueSent
	}
	store := &flakyStore{memRepo: h.repo}
	store.getFails.Store(true)
	h.svc.repo = store
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.svc.Start(ctx)
	stop := func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		h.svc.Stop(stopCtx)
	}
	defer stop()
	time.Sleep(50 * time.Millisecond)
	if st := q.state("connected-post"); st != automation.QueueSent {
		t.Fatalf("connected POST state %q while the automation cannot be read, want sent", st)
	}

	store.getFails.Store(false)
	h.svc.kick()
	waitFor(t, "the rows to be settled", func() bool {
		return q.state("connected-post") == automation.QueueHeld && q.state("connected-put") == "" && hits.Load() == 1
	})
	time.Sleep(100 * time.Millisecond)
	stop()
	if hits.Load() != 1 {
		t.Fatalf("the tool received %d requests, want 1 (the PUT only)", hits.Load())
	}
	uncertain := 0
	for _, d := range h.repo.sent {
		if d.ID == "connected-post" && d.Outcome == automation.OutcomeUncertain {
			uncertain++
		}
	}
	if uncertain != 1 {
		t.Fatalf("history %+v", h.repo.sent)
	}
}

// A queue that cannot be recovered at start is recovered later, and nothing
// is claimed before: a send the previous run had claimed is sent once.
func TestQueue_AFailedRecoveryIsRetriedBeforeAnyClaim(t *testing.T) {
	var hits atomic.Int32
	h := newHarness(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	post := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	q := h.queue()
	for _, row := range []*automation.QueuedSend{
		queued("claimed", post.ID, automation.QueueSending),
		queued("connected-post", post.ID, automation.QueueSent),
	} {
		state := row.State
		if ok, _ := q.Enqueue(context.Background(), row, 10); !ok {
			t.Fatal("enqueue")
		}
		q.rows[row.ID].State = state
	}
	fq := &flakyRecover{memQueue: q}
	fq.fails.Store(true)
	h.svc.queue = fq
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.svc.Start(ctx)
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		h.svc.Stop(stopCtx)
	}()
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("the tool received %d requests before the recovery", hits.Load())
	}

	fq.fails.Store(false)
	h.svc.kick()
	waitFor(t, "the recovery", func() bool {
		return q.state("connected-post") == automation.QueueHeld && q.state("claimed") == "" && hits.Load() == 1
	})
}

// A send left connected that nothing could settle for a day is dropped, as
// uncertain: it may have reached the tool.
func TestQueue_AConnectedSendNeverSettledIsPrunedAsUncertain(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	post := h.save(t, SaveInput{Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		URL: "http://radarr.lan:7878/x", ConfirmedIP: "192.168.50.10"})
	q := h.queue()
	row := queued("stale", post.ID, automation.QueueSent)
	row.CreatedAt = time.Now().Add(-48 * time.Hour)
	if ok, _ := q.Enqueue(context.Background(), row, 10); !ok {
		t.Fatal("enqueue")
	}
	q.rows["stale"].State = automation.QueueSent
	q.updated["stale"] = time.Now().Add(-25 * time.Hour)
	h.svc.unresolved = []*automation.QueuedSend{clone(q.rows["stale"])}
	h.svc.prune(context.Background())
	if st := q.state("stale"); st != "" {
		t.Fatalf("stale connected send still queued as %q", st)
	}
	if len(h.svc.unresolved) != 0 {
		t.Fatalf("the pruned send is still to settle: %+v", h.svc.unresolved)
	}
	if d := h.last(); d == nil || d.ID != "stale" || d.Outcome != automation.OutcomeUncertain {
		t.Fatalf("history %+v", d)
	}
}
