package fakes

import (
	"context"
	"sort"
	"sync"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// FakeTrashRecordRepo keeps trash records in memory.
type FakeTrashRecordRepo struct {
	mu      sync.Mutex
	rows    map[string]library.TrashRecord
	ErrSave error
}

func NewFakeTrashRecordRepo() *FakeTrashRecordRepo {
	return &FakeTrashRecordRepo{rows: map[string]library.TrashRecord{}}
}

func (r *FakeTrashRecordRepo) Save(_ context.Context, rec *library.TrashRecord) error {
	if r.ErrSave != nil {
		return r.ErrSave
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[rec.TrashedPath] = *rec
	return nil
}

func (r *FakeTrashRecordRepo) Get(_ context.Context, trashedPath string) (*library.TrashRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[trashedPath]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &rec, nil
}

func (r *FakeTrashRecordRepo) List(context.Context) ([]*library.TrashRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*library.TrashRecord, 0, len(r.rows))
	for _, rec := range r.rows {
		out = append(out, &rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TrashedPath < out[j].TrashedPath })
	return out, nil
}

func (r *FakeTrashRecordRepo) Delete(_ context.Context, trashedPaths []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range trashedPaths {
		delete(r.rows, p)
	}
	return nil
}
