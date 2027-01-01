package fakes

import (
	"context"
	"sync"
)

// FakeManualMatchRepository is an in-memory metadata.ManualMatchRepository.
type FakeManualMatchRepository struct {
	mu    sync.Mutex
	items map[string]bool
	Err   error
}

func NewFakeManualMatchRepository() *FakeManualMatchRepository {
	return &FakeManualMatchRepository{items: map[string]bool{}}
}

func (r *FakeManualMatchRepository) Mark(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	r.items[id] = true
	return nil
}

func (r *FakeManualMatchRepository) Clear(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	delete(r.items, id)
	return nil
}

func (r *FakeManualMatchRepository) IsManual(_ context.Context, id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.items[id], r.Err
}
