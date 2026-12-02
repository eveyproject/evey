package fakes

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
)

// FakeFulfillments is an in-memory mediarequest.FulfillmentRepository and
// mediarequest.FulfillerSetting, with the same conditional transitions as
// the SQL one. Requests, when set, is read for SetProgress's "still
// approved" condition.
type FakeFulfillments struct {
	mu       sync.Mutex
	rows     map[string]*mediarequest.Fulfillment
	plugin   string
	refKey   []byte
	Requests *FakeRepository
}

func NewFakeFulfillments(requests *FakeRepository) *FakeFulfillments {
	return &FakeFulfillments{rows: map[string]*mediarequest.Fulfillment{}, Requests: requests}
}

// Row returns a copy of a request's hand-over, nil when none.
func (f *FakeFulfillments) Row(requestID string) *mediarequest.Fulfillment {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.rows[requestID]; ok {
		c := *r
		return &c
	}
	return nil
}

// Drop removes a request's hand-over, as the SQL cascade does when the
// request is deleted.
func (f *FakeFulfillments) Drop(requestID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, requestID)
}

// Put stores a row as given.
func (f *FakeFulfillments) Put(r *mediarequest.Fulfillment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := *r
	if c.Generation == 0 {
		c.Generation = 1
	}
	f.rows[r.RequestID] = &c
}

func (f *FakeFulfillments) in(r *mediarequest.Fulfillment, states ...mediarequest.FulfillmentState) bool {
	return r != nil && slices.Contains(states, r.State)
}

func rearm(r *mediarequest.Fulfillment, pluginID string, at time.Time) {
	*r = mediarequest.Fulfillment{RequestID: r.RequestID, Generation: r.Generation + 1, PluginID: pluginID, State: mediarequest.FulfillPending,
		NextAttemptAt: &at, CreatedAt: r.CreatedAt, UpdatedAt: at}
}

func (f *FakeFulfillments) Entrust(_ context.Context, requestID, pluginID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if r == nil {
		f.rows[requestID] = &mediarequest.Fulfillment{RequestID: requestID, Generation: 1, PluginID: pluginID, State: mediarequest.FulfillPending,
			NextAttemptAt: &at, CreatedAt: at, UpdatedAt: at}
		return true, nil
	}
	if !f.in(r, mediarequest.FulfillRefused, mediarequest.FulfillFailed, mediarequest.FulfillCancelled, mediarequest.FulfillDone) {
		return false, nil
	}
	rearm(r, pluginID, at)
	return true, nil
}

func (f *FakeFulfillments) Get(_ context.Context, requestID string) (*mediarequest.Fulfillment, error) {
	if r := f.Row(requestID); r != nil {
		return r, nil
	}
	return nil, mediarequest.ErrFulfillmentNotFound
}

func (f *FakeFulfillments) ByRequestIDs(_ context.Context, ids []string) (map[string]*mediarequest.Fulfillment, error) {
	out := map[string]*mediarequest.Fulfillment{}
	for _, id := range ids {
		if r := f.Row(id); r != nil {
			out[id] = r
		}
	}
	return out, nil
}

func (f *FakeFulfillments) Due(_ context.Context, now time.Time, limit int) ([]*mediarequest.Fulfillment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*mediarequest.Fulfillment
	for _, r := range f.rows {
		if r.State == mediarequest.FulfillPending && (r.NextAttemptAt == nil || !r.NextAttemptAt.After(now)) {
			c := *r
			out = append(out, &c)
		}
	}
	slices.SortFunc(out, func(a, b *mediarequest.Fulfillment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *FakeFulfillments) Claim(_ context.Context, requestID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if !f.in(r, mediarequest.FulfillPending) {
		return false, nil
	}
	r.State, r.Attempts, r.SentAt, r.NextAttemptAt, r.UpdatedAt = mediarequest.FulfillSending, r.Attempts+1, &at, nil, at
	return true, nil
}

func (f *FakeFulfillments) Settle(_ context.Context, requestID string, out mediarequest.SettleOutcome, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if !f.in(r, mediarequest.FulfillSending) {
		return nil
	}
	r.State, r.ExternalRef, r.AnswerMessage, r.Error, r.NextAttemptAt, r.UpdatedAt = out.State, out.ExternalRef, out.AnswerMessage, out.Error, out.NextAttemptAt, at
	return nil
}

func (f *FakeFulfillments) Cancel(_ context.Context, requestID string, state mediarequest.FulfillmentState, reason string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if !f.in(r, mediarequest.FulfillPending) {
		return false, nil
	}
	r.State, r.Error, r.NextAttemptAt, r.UpdatedAt = state, reason, nil, at
	return true, nil
}

func (f *FakeFulfillments) RecoverSending(_ context.Context, reason string, at time.Time) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for id, r := range f.rows {
		if r.State == mediarequest.FulfillSending {
			r.State, r.Error, r.UpdatedAt = mediarequest.FulfillUncertain, reason, at
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *FakeFulfillments) SetProgress(ctx context.Context, requestID string, generation int, pluginID string, p mediarequest.Progress) (mediarequest.ProgressWrite, error) {
	approved := false
	if f.Requests != nil {
		if req, err := f.Requests.GetByID(ctx, requestID); err == nil {
			approved = req.Status == mediarequest.StatusApproved
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if r == nil || r.PluginID != pluginID || generation > r.Generation {
		return mediarequest.ProgressNotEntrusted, nil
	}
	if generation < r.Generation {
		return mediarequest.ProgressSuperseded, nil
	}
	final := r.ProgressStatus == mediarequest.ProgressImported || r.ProgressStatus == mediarequest.ProgressFailed
	if !approved || final || !f.in(r, mediarequest.FulfillSending, mediarequest.FulfillAccepted, mediarequest.FulfillUncertain) {
		return mediarequest.ProgressClosed, nil
	}
	r.ProgressStatus, r.Progress, r.ProgressMessage, r.ProgressAt = p.Status, p.Percent, p.Message, &p.At
	return mediarequest.ProgressWritten, nil
}

func (f *FakeFulfillments) Rearm(_ context.Context, requestID, pluginID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if r == nil || !r.CanResend() {
		return false, nil
	}
	rearm(r, pluginID, at)
	return true, nil
}

func (f *FakeFulfillments) Confirm(_ context.Context, requestID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[requestID]
	if !f.in(r, mediarequest.FulfillUncertain) {
		return false, nil
	}
	r.State, r.Error, r.UpdatedAt = mediarequest.FulfillAccepted, "", at
	return true, nil
}

func (f *FakeFulfillments) MarkDone(_ context.Context, requestID string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.rows[requestID]; r != nil {
		r.State, r.NextAttemptAt, r.UpdatedAt = mediarequest.FulfillDone, nil, at
	}
	return nil
}

func (f *FakeFulfillments) FulfillerPluginID(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.plugin, nil
}

func (f *FakeFulfillments) RequesterRefKey(context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refKey == nil {
		f.refKey = make([]byte, 32)
		_, _ = rand.Read(f.refKey)
	}
	return f.refKey, nil
}

func (f *FakeFulfillments) SetFulfillerPluginID(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.plugin = id
	return nil
}

var (
	_ mediarequest.FulfillmentRepository = (*FakeFulfillments)(nil)
	_ mediarequest.FulfillerSetting      = (*FakeFulfillments)(nil)
)
