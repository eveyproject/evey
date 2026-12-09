package library

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// gatedMediaItemRepo holds every episode lookup until release is closed: the
// point a pass reaches once it has listed the season and read the attempt counts.
type gatedMediaItemRepo struct {
	*fakeMediaItemRepo
	entered chan struct{}
	once    sync.Once
	release chan struct{}
}

func (r *gatedMediaItemRepo) GetByID(ctx context.Context, id shared.MediaItemID) (*domainlibrary.MediaItem, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.release
	return r.fakeMediaItemRepo.GetByID(ctx, id)
}

// Triggers that land on a season while a pass is in flight fold into one
// further pass. Stacked, each would decode the episode from attempt counts read
// before it waited, past the cap.
func TestDetectSeason_TriggersDuringAPassFoldIntoOneMorePass(t *testing.T) {
	t.Parallel()
	idx := 1
	ep := &domainlibrary.MediaItem{
		ID: shared.MediaItemID("ep-1"), Type: domainlibrary.Episode, IndexNumber: &idx,
		File: &domainlibrary.MediaFile{Path: "/tmp/x.mkv", Duration: mustDurationMs(t, 42*60*1000)},
	}
	segments := &fakeSegmentRepo{}
	items := &gatedMediaItemRepo{
		fakeMediaItemRepo: &fakeMediaItemRepo{siblings: []*domainlibrary.MediaItem{ep}},
		entered:           make(chan struct{}),
		release:           make(chan struct{}),
	}
	svc := NewIntroDetectionService(segments, &fakeTrickplayRepo{}, items,
		&fakeConfigRepo{}, &fakeDetector{}, "/tmp/trickplay").WithMaxParallelDetections(1)

	first := make(chan struct{})
	go func() {
		defer close(first)
		svc.detectSeason(context.Background(), "season-id")
	}()
	<-items.entered

	const triggers = 5
	var late sync.WaitGroup
	for range triggers {
		late.Go(func() { svc.detectSeason(context.Background(), "season-id") })
	}
	folded := make(chan struct{})
	go func() {
		defer close(folded)
		late.Wait()
	}()
	returnedAtOnce := true
	select {
	case <-folded:
	case <-time.After(2 * time.Second):
		returnedAtOnce = false
	}
	close(items.release)
	<-first
	<-folded

	require.True(t, returnedAtOnce, "a trigger on a season already being walked returns without walking it")
	segments.mu.Lock()
	got := segments.attempts["ep-1"].count
	segments.mu.Unlock()
	assert.Equal(t, 2, got, "the pass in flight, then one pass for every trigger it missed")
	assert.LessOrEqual(t, got, maxIntroDetectionAttempts)
}
