package fakes

import (
	"context"
	"maps"
	"sync"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

var ErrNotFound = shared.ErrNotFound

type FakePluginRepository struct {
	mu    sync.RWMutex
	items map[string]*plugin.Plugin
	Err   error
	// CreateErr fails only Create, leaving lookups (GetByName/GetByID) working -
	// used to exercise the "DB write fails after extraction" cleanup path without
	// short-circuiting the earlier existing-plugin lookup.
	CreateErr error
	// UpdateErr fails only Update, for the "files swapped, row not written" path.
	UpdateErr error
}

func NewFakePluginRepository() *FakePluginRepository {
	return &FakePluginRepository{items: make(map[string]*plugin.Plugin)}
}

func (r *FakePluginRepository) Create(_ context.Context, p *plugin.Plugin) error {
	if r.Err != nil {
		return r.Err
	}
	if r.CreateErr != nil {
		return r.CreateErr
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[p.ID] = p
	return nil
}

func (r *FakePluginRepository) GetByID(_ context.Context, id string) (*plugin.Plugin, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return p, nil
}

func (r *FakePluginRepository) GetByName(_ context.Context, name string) (*plugin.Plugin, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.items {
		if p.Name == name {
			return p, nil
		}
	}
	return nil, ErrNotFound
}

func (r *FakePluginRepository) List(_ context.Context) ([]*plugin.Plugin, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*plugin.Plugin, 0, len(r.items))
	for _, p := range r.items {
		result = append(result, p)
	}
	return result, nil
}

func (r *FakePluginRepository) Update(_ context.Context, p *plugin.Plugin) error {
	if r.Err != nil {
		return r.Err
	}
	if r.UpdateErr != nil {
		return r.UpdateErr
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.items[p.ID]
	if !ok {
		return ErrNotFound
	}
	// Like the SQL: Update never writes the update follow-up columns.
	p.UpdateSource, p.UpdateSourceID, p.AutoUpdate, p.UpdateState = old.UpdateSource, old.UpdateSourceID, old.AutoUpdate, old.UpdateState
	// Nor the admin's choice of UI mode.
	p.UIMode = old.UIMode
	r.items[p.ID] = p
	return nil
}

// SetUpdateFollow writes ONLY the source and the auto-update switch.
func (r *FakePluginRepository) SetUpdateFollow(_ context.Context, id, source string, sourceID int64, autoUpdate bool) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	p.UpdateSource, p.UpdateSourceID, p.AutoUpdate = source, sourceID, autoUpdate
	return nil
}

// SetUIMode writes ONLY the admin's choice of UI mode.
func (r *FakePluginRepository) SetUIMode(_ context.Context, id string, mode plugin.UIMode) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	p.UIMode = mode
	return nil
}

// SetUpdateState writes ONLY the last check's record.
func (r *FakePluginRepository) SetUpdateState(_ context.Context, id string, state plugin.UpdateState) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	p.UpdateState = state
	return nil
}

// UpdateConfig writes ONLY the config field, exactly like the SQL it stands in
// for. Making the fake take the whole struct here would hide the very bug the
// narrow write exists to prevent: a test would pass while the real UPDATE
// replayed permissions and enabled.
// SetConfigValue writes one key into the config the fake holds NOW, like the
// single-statement jsonb_set it stands in for.
func (r *FakePluginRepository) SetConfigValue(_ context.Context, id, key string, value any, maxKeys int) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	if _, exists := p.Config[key]; !exists && len(p.Config) >= maxKeys {
		return plugin.ErrConfigFull
	}
	cp := make(map[string]any, len(p.Config)+1)
	maps.Copy(cp, p.Config)
	cp[key] = value
	p.Config = cp
	return nil
}

func (r *FakePluginRepository) UpdateConfig(_ context.Context, id string, config map[string]any) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	cp := make(map[string]any, len(config))
	maps.Copy(cp, config)
	p.Config = cp
	return nil
}

func (r *FakePluginRepository) Delete(_ context.Context, id string) error {
	if r.Err != nil {
		return r.Err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}
