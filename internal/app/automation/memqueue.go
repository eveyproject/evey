package automation

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/automation"
)

// memQueue is the queue of a service built without one (tests): the same
// states as the durable queue, in memory.
type memQueue struct {
	mu   sync.Mutex
	rows map[string]*automation.QueuedSend
	// updated is when each row last changed state.
	updated map[string]time.Time
}

func newMemQueue() *memQueue {
	return &memQueue{rows: map[string]*automation.QueuedSend{}, updated: map[string]time.Time{}}
}

func clone(q *automation.QueuedSend) *automation.QueuedSend {
	c := *q
	return &c
}

func (m *memQueue) Enqueue(_ context.Context, q *automation.QueuedSend, maxRows int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) >= maxRows {
		return false, nil
	}
	if _, ok := m.rows[q.ID]; ok {
		return false, nil
	}
	c := clone(q)
	c.State = automation.QueuePending
	m.rows[q.ID] = c
	m.updated[q.ID] = q.CreatedAt
	return true, nil
}

func (m *memQueue) Claim(_ context.Context, now time.Time, limit int) ([]*automation.QueuedSend, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []*automation.QueuedSend
	for _, q := range m.rows {
		if q.State == automation.QueuePending && !q.NextAttemptAt.After(now) {
			due = append(due, q)
		}
	}
	slices.SortFunc(due, func(a, b *automation.QueuedSend) int { return a.NextAttemptAt.Compare(b.NextAttemptAt) })
	if len(due) > limit {
		due = due[:limit]
	}
	out := make([]*automation.QueuedSend, 0, len(due))
	for _, q := range due {
		q.State = automation.QueueSending
		m.updated[q.ID] = now
		out = append(out, clone(q))
	}
	return out, nil
}

func (m *memQueue) SetState(_ context.Context, id, state string, attempts int, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if q, ok := m.rows[id]; ok {
		q.State, q.Attempts, q.NextAttemptAt = state, attempts, next
		m.updated[id] = time.Now()
	}
	return nil
}

func (m *memQueue) Next(context.Context) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var next time.Time
	found := false
	for _, q := range m.rows {
		if q.State == automation.QueuePending && (!found || q.NextAttemptAt.Before(next)) {
			next, found = q.NextAttemptAt, true
		}
	}
	return next, found, nil
}

func (m *memQueue) MarkSent(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.rows[id]
	if !ok || (q.State != automation.QueueSending && q.State != automation.QueueSent) {
		return automation.ErrNotFound
	}
	q.State = automation.QueueSent
	m.updated[id] = time.Now()
	return nil
}

func (m *memQueue) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	delete(m.updated, id)
	return nil
}

func (m *memQueue) Requeue(_ context.Context, automationID, id string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.rows[id]
	if !ok || q.AutomationID != automationID || q.State != automation.QueueHeld {
		return false, nil
	}
	q.State, q.Attempts, q.NextAttemptAt = automation.QueuePending, 0, now
	m.updated[id] = now
	return true, nil
}

func (m *memQueue) Recover(context.Context) ([]*automation.QueuedSend, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*automation.QueuedSend
	for _, q := range m.rows {
		switch q.State {
		case automation.QueueSending:
			q.State = automation.QueuePending
		case automation.QueueSent:
			out = append(out, clone(q))
		}
	}
	return out, nil
}

func (m *memQueue) Prune(_ context.Context, heldBefore, pendingBefore time.Time) ([]*automation.QueuedSend, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*automation.QueuedSend
	for id, q := range m.rows {
		switch {
		case q.State == automation.QueueHeld && m.updated[id].Before(heldBefore):
			delete(m.rows, id)
		case q.State == automation.QueuePending && q.CreatedAt.Before(pendingBefore) && m.updated[id].Before(pendingBefore),
			q.State == automation.QueueSent && m.updated[id].Before(pendingBefore):
			out = append(out, clone(q))
			delete(m.rows, id)
		}
	}
	return out, nil
}

// state is a row's state, "" when it is gone (tests).
func (m *memQueue) state(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if q, ok := m.rows[id]; ok {
		return q.State
	}
	return ""
}
