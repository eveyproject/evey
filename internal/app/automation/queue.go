package automation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/pkg/bgloop"
)

// ErrNotResendable: the send is not held in the queue (delivered, too old,
// or still pending).
var ErrNotResendable = errors.New("this send cannot be sent again")

const (
	// maxQueued bounds the durable queue; an event beyond it is dropped and
	// the drop is written in the history.
	maxQueued = 10000
	// heldRetention is how long a send that ended without a delivery stays
	// resendable.
	heldRetention = 7 * 24 * time.Hour
	// pendingRetention drops a send still waiting after a long stop.
	pendingRetention = 24 * time.Hour
	pollInterval     = 5 * time.Second
	pruneInterval    = 10 * time.Minute
	// sendTimeout bounds one send, its retries excluded.
	sendTimeout = time.Minute
)

// idempotent reports a request the tool may receive twice without a second
// effect: a GET, PUT or DELETE the administrator wrote. A webhook, a POST
// or a PATCH is not.
func idempotent(a *automation.Automation) bool {
	if a.Action != automation.ActionHTTP {
		return false
	}
	switch a.Method {
	case http.MethodGet, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

// enqueue stores one send of an event in the durable queue and wakes the
// sender. A full queue drops it, and says so in the history.
func (s *Service) enqueue(ctx context.Context, a *automation.Automation, f *eventFacts, vars automation.Vars) {
	payload, err := json.Marshal(f.payload)
	if err != nil {
		payload = []byte("null")
	}
	now := s.now()
	q := &automation.QueuedSend{
		ID: uuid.New().String(), AutomationID: a.ID, Event: f.name, RequestID: f.requestID(),
		Payload: string(payload), Vars: vars, NextAttemptAt: now, CreatedAt: now,
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	ok, err := s.queue.Enqueue(wctx, q, maxQueued)
	if err != nil || !ok {
		reason := "dropped: send queue full"
		if err != nil {
			s.log.Error("automation: enqueue failed", "automation", a.ID, "err", err)
			reason = "dropped: the send could not be queued"
		}
		s.record(wctx, a, &automation.Delivery{ID: q.ID, Event: f.name, Error: reason,
			Outcome: automation.OutcomeFailed}, q.RequestID)
		return
	}
	s.kick()
}

func (s *Service) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start resumes the queue left by the previous run, then sends what is due
// until Stop or ctx ends. A send that may have reached the tool when the
// server stopped is sent again only if its method is idempotent; otherwise
// it is held as uncertain, for the administrator to resend.
func (s *Service) Start(ctx context.Context) {
	if s.demo {
		return
	}
	s.recoverQueue(ctx)
	s.loopDone = make(chan struct{})
	go func() {
		defer close(s.loopDone)
		lastPrune := time.Time{}
		for {
			bgloop.Tick("automation.queue", func() {
				// Nothing is claimed before the recovery: it would take this
				// run's own sends for the previous run's.
				if s.recoverQueue(ctx); !s.recovered {
					return
				}
				if s.now().Sub(lastPrune) >= pruneInterval {
					lastPrune = s.now()
					s.prune(ctx)
				}
				s.dispatchDue(ctx)
			})
			wait := pollInterval
			if next, ok, err := s.queue.Next(ctx); err == nil && ok {
				if d := next.Sub(s.now()); d < wait {
					wait = max(d, 10*time.Millisecond)
				}
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-s.stop:
				t.Stop()
				return
			case <-s.wake:
				t.Stop()
			case <-t.C:
			}
		}
	}()
}

// Stop ends the claims, then waits for the sends in flight, at most until
// ctx ends. One cut by the deadline is resumed at the next start.
func (s *Service) Stop(ctx context.Context) {
	s.stopOnce.Do(func() { close(s.stop) })
	if s.loopDone != nil {
		<-s.loopDone
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.log.Warn("automation: sends still in flight at shutdown, resumed at the next start")
	}
}

// Wait sends everything the queue holds, retries included, and returns when
// nothing is pending any more (tests).
func (s *Service) Wait() {
	ctx := context.Background()
	for {
		s.wg.Wait()
		next, ok, err := s.queue.Next(ctx)
		if err != nil || !ok {
			return
		}
		if d := next.Sub(s.now()); d > 0 {
			time.Sleep(d)
		}
		s.dispatchDue(ctx)
	}
}

func (s *Service) stopping() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

// dispatchDue claims the due sends the free slots can take.
func (s *Service) dispatchDue(ctx context.Context) {
	if s.stopping() {
		return
	}
	free := cap(s.sem) - len(s.sem)
	if free <= 0 {
		return
	}
	claimed, err := s.queue.Claim(ctx, s.now(), free)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.log.Error("automation: claim failed", "err", err)
		}
		return
	}
	for _, q := range claimed {
		s.sem <- struct{}{}
		s.wg.Add(1)
		go func(q *automation.QueuedSend) {
			defer s.wg.Done()
			defer func() { <-s.sem }()
			defer func() {
				if r := recover(); r != nil {
					s.log.Error("automation: send panic", "automation", q.AutomationID, "recover", r)
				}
			}()
			// Its own context: a shutdown lets the send finish rather than
			// cutting it after the request left.
			dctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
			defer cancel()
			s.attemptQueued(dctx, q)
		}(q)
	}
	if len(claimed) == free {
		s.kick()
	}
}

// attemptQueued makes one attempt of a queued send and decides what follows:
// delivered, retried, or held for a manual resend.
func (s *Service) attemptQueued(ctx context.Context, q *automation.QueuedSend) {
	a, err := s.repo.Get(ctx, q.AutomationID)
	if errors.Is(err, automation.ErrNotFound) {
		if derr := s.queue.Delete(ctx, q.ID); derr != nil {
			s.log.Warn("automation: dequeue failed", "send", q.ID, "err", derr)
		}
		return
	}
	if err != nil {
		s.setState(ctx, q.ID, automation.QueuePending, q.Attempts, s.now().Add(30*time.Second))
		return
	}
	d := &automation.Delivery{ID: q.ID, Event: q.Event, Attempts: q.Attempts + 1}
	if !a.Enabled {
		d.Error, d.Outcome, d.Attempts = "not sent: the automation is turned off", automation.OutcomeFailed, q.Attempts
		s.setState(ctx, q.ID, automation.QueueHeld, q.Attempts, s.now())
		s.record(ctx, a, d, q.RequestID)
		return
	}
	f := &eventFacts{name: q.Event, payload: json.RawMessage(q.Payload), at: q.CreatedAt}
	res := s.attempt(ctx, a, f, q.Vars, q.ID, func() error { return s.queue.MarkSent(ctx, q.ID) })
	d.StatusCode, d.Error = res.code, res.errText()
	if res.delivered() {
		d.Outcome = automation.OutcomeDelivered
		if err := s.queue.Delete(ctx, q.ID); err != nil {
			s.log.Warn("automation: dequeue failed", "automation", a.ID, "err", err)
		}
		s.record(ctx, a, d, q.RequestID)
		return
	}
	if res.retryable(idempotent(a)) && q.Attempts < len(s.retryDelays) {
		s.setState(ctx, q.ID, automation.QueuePending, d.Attempts, s.now().Add(s.retryDelays[q.Attempts]))
		return
	}
	d.Outcome = res.outcome()
	s.setState(ctx, q.ID, automation.QueueHeld, d.Attempts, s.now())
	s.record(ctx, a, d, q.RequestID)
}

// setState reports whether the move was written.
func (s *Service) setState(ctx context.Context, id, state string, attempts int, next time.Time) bool {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.queue.SetState(wctx, id, state, attempts, next); err != nil {
		s.log.Error("automation: queue update failed", "send", id, "err", err)
		return false
	}
	return true
}

// recoverQueue runs before the first claim: a send claimed by the previous
// run that never connected is pending again (nothing left the server); one
// that connected may have reached the tool. It runs again at each tick until
// the queue is recovered and every such send is settled, so a database
// unavailable at start leaves none of them stuck.
func (s *Service) recoverQueue(ctx context.Context) {
	if !s.recovered {
		inflight, err := s.queue.Recover(ctx)
		if err != nil {
			s.log.Error("automation: queue recovery failed", "err", err)
			return
		}
		s.recovered, s.unresolved = true, inflight
		if len(inflight) > 0 {
			s.log.Info("automation: queue resumed", "connected_at_stop", len(inflight))
		}
	}
	s.unresolved = slices.DeleteFunc(s.unresolved, func(q *automation.QueuedSend) bool { return s.settle(ctx, q) })
}

// settle decides a send the previous run had connected: sent again for an
// idempotent method, otherwise held as uncertain. False leaves it to the next
// tick, still connected.
func (s *Service) settle(ctx context.Context, q *automation.QueuedSend) bool {
	a, err := s.repo.Get(ctx, q.AutomationID)
	if errors.Is(err, automation.ErrNotFound) {
		if derr := s.queue.Delete(ctx, q.ID); derr != nil {
			s.log.Warn("automation: dequeue failed", "send", q.ID, "err", derr)
			return false
		}
		return true
	}
	if err != nil {
		s.log.Warn("automation: a send connected at the last stop waits for its automation", "send", q.ID, "err", err)
		return false
	}
	if idempotent(a) {
		return s.setState(ctx, q.ID, automation.QueuePending, q.Attempts, s.now())
	}
	if !s.setState(ctx, q.ID, automation.QueueHeld, q.Attempts+1, s.now()) {
		return false
	}
	s.record(ctx, a, &automation.Delivery{ID: q.ID, Event: q.Event, Attempts: q.Attempts + 1,
		Error: "the server stopped while this request was being sent: it may have reached the tool", Outcome: automation.OutcomeUncertain}, q.RequestID)
	return true
}

func (s *Service) prune(ctx context.Context) {
	expired, err := s.queue.Prune(ctx, s.now().Add(-heldRetention), s.now().Add(-pendingRetention))
	if err != nil {
		s.log.Warn("automation: queue prune failed", "err", err)
		return
	}
	for _, q := range expired {
		s.unresolved = slices.DeleteFunc(s.unresolved, func(u *automation.QueuedSend) bool { return u.ID == q.ID })
		d := &automation.Delivery{ID: q.ID, Event: q.Event, Attempts: q.Attempts,
			Error: "not sent within a day: dropped", Outcome: automation.OutcomeFailed}
		if q.State == automation.QueueSent {
			d.Attempts++
			d.Error, d.Outcome = "not settled within a day after the server stopped while it was being sent: dropped, it may have reached the tool", automation.OutcomeUncertain
		}
		if a, err := s.repo.Get(ctx, q.AutomationID); err == nil {
			s.record(ctx, a, d, q.RequestID)
		}
	}
}

// Resend sends again, once, a send held after it failed or ended uncertain,
// with the same delivery id.
func (s *Service) Resend(ctx context.Context, automationID, deliveryID string) error {
	if s.demo {
		return ErrDemo
	}
	if _, err := s.repo.Get(ctx, automationID); err != nil {
		return err
	}
	ok, err := s.queue.Requeue(ctx, automationID, deliveryID, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotResendable
	}
	s.kick()
	return nil
}
