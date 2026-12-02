package fakes

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
)

type FakeServerConfigRepository struct {
	mu    sync.RWMutex
	items map[string]*shared.ServerConfigEntry
	Err   error
}

func NewFakeServerConfigRepository() *FakeServerConfigRepository {
	return &FakeServerConfigRepository{items: make(map[string]*shared.ServerConfigEntry)}
}

// Get refuses a declared secret, as the real store does.
func (r *FakeServerConfigRepository) Get(ctx context.Context, key string) (*shared.ServerConfigEntry, error) {
	if shared.IsSecretKey(key) {
		return nil, fmt.Errorf("%w: %s", shared.ErrSecretRead, key)
	}
	return r.get(key)
}

// GetSealedSecret returns a declared secret as stored.
func (r *FakeServerConfigRepository) GetSealedSecret(_ context.Context, key string) (*shared.ServerConfigEntry, error) {
	if !shared.IsSecretKey(key) {
		return nil, fmt.Errorf("%s is not a declared secret", key)
	}
	return r.get(key)
}

func (r *FakeServerConfigRepository) get(key string) (*shared.ServerConfigEntry, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.items[key]
	if !ok {
		return nil, shared.ErrNotFound
	}
	c := *e
	return &c, nil
}

func (r *FakeServerConfigRepository) Set(_ context.Context, key, value string) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[key] = &shared.ServerConfigEntry{Key: key, Value: value, UpdatedAt: time.Now()}
	return nil
}

func (r *FakeServerConfigRepository) Delete(_ context.Context, key string) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, key)
	return nil
}

func (r *FakeServerConfigRepository) List(_ context.Context) ([]*shared.ServerConfigEntry, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*shared.ServerConfigEntry, 0, len(r.items))
	for _, e := range r.items {
		c := *e
		c.Value = shared.ListedValue(c.Key, c.Value)
		result = append(result, &c)
	}
	return result, nil
}

var _ shared.ServerConfigSecretReader = (*FakeServerConfigRepository)(nil)
