package library

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// Idle box: the budget is plain working time and its end counts as a spent
// budget, which failureConsumesAttempt still recognises as a deadline.
func TestWithEpisodeBudget_IdleBoxSpendsTheBudget(t *testing.T) {
	t.Parallel()
	ctx, cancel := withEpisodeBudget(context.Background(), 30*time.Millisecond, time.Hour, 2*time.Millisecond,
		func() bool { return false })
	defer cancel()

	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the budget never ended on an idle box")
	}
	cause := episodeBudgetCause(ctx)
	require.ErrorIs(t, cause, errEpisodeBudgetSpent)
	assert.True(t, failureConsumesAttempt(cause), "a budget spent working must still park a slow file")
}

// Busy box: the decode is SIGSTOPped, so its budget clock must stand still;
// only the wall cap ends it, and that end never consumes an attempt.
func TestWithEpisodeBudget_ClockStandsStillWhileBusy(t *testing.T) {
	t.Parallel()
	ctx, cancel := withEpisodeBudget(context.Background(), 30*time.Millisecond, 300*time.Millisecond, 2*time.Millisecond,
		func() bool { return true })
	defer cancel()

	select {
	case <-ctx.Done():
		t.Fatalf("the budget ended while the box was busy the whole time: %v", context.Cause(ctx))
	case <-time.After(150 * time.Millisecond):
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the wall cap never ended a run held busy")
	}
	cause := episodeBudgetCause(ctx)
	require.ErrorIs(t, cause, errEpisodeHeldBusy)
	assert.False(t, failureConsumesAttempt(cause), "a run held by playback is not the episode's fault")
}

// The budget resumes where it stopped once playback ends.
func TestWithEpisodeBudget_ResumesWhenPlaybackEnds(t *testing.T) {
	t.Parallel()
	var busy atomic.Bool
	busy.Store(true)
	ctx, cancel := withEpisodeBudget(context.Background(), 30*time.Millisecond, time.Hour, 2*time.Millisecond, busy.Load)
	defer cancel()

	time.Sleep(100 * time.Millisecond)
	require.NoError(t, ctx.Err(), "no working time was spent yet")
	busy.Store(false)
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the budget never ran once the box went idle")
	}
	require.ErrorIs(t, episodeBudgetCause(ctx), errEpisodeBudgetSpent)
}

// The caller's own cancel is not the budget's verdict.
func TestEpisodeBudgetCause_IgnoresTheCallersCancel(t *testing.T) {
	t.Parallel()
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, cancel := withEpisodeBudget(parent, time.Hour, time.Hour, time.Millisecond, func() bool { return false })
	defer cancel()
	cancelParent()
	<-ctx.Done()
	assert.NoError(t, episodeBudgetCause(ctx))
}

// heldFallbackDetector reproduces the prod run: the silence pass only returns
// once the budget ends, handing back the sliver it had (a 1.3 s "intro" at
// 0:00) without an error, the way every pass soft-fails on an ended context.
type heldFallbackDetector struct {
	*fakeDetector
}

func (d heldFallbackDetector) AudioFallback(ctx context.Context, _ string, _ float64) (int64, int64, bool, error) {
	<-ctx.Done()
	return 0, 1_327, true, nil
}

func heldSeasonService(t *testing.T, busy func() bool) (*IntroDetectionService, *fakeSegmentRepo, shared.MediaItemID) {
	t.Helper()
	parentID := "season-held"
	epID := shared.MediaItemID("ep-held")
	dur, _ := shared.NewDurationMs(1_200_000)
	siblings := []*domainlibrary.MediaItem{{
		ID: epID, Type: domainlibrary.Episode, ParentID: parentID,
		File: &domainlibrary.MediaFile{Path: "/tv/ep.mkv", Duration: dur},
	}}
	segRepo := &fakeSegmentRepo{}
	svc := newTestServiceFull(heldFallbackDetector{&fakeDetector{}}, segRepo,
		&fakeMediaItemRepo{siblings: siblings}, &fakeTrickplayRepo{})
	svc.WithBusyChecker(busy)
	svc.episodeBudget = 30 * time.Millisecond
	svc.episodeWallCap = 200 * time.Millisecond
	svc.budgetPoll = 2 * time.Millisecond
	return svc, segRepo, epID
}

// The prod failure: a session counted live the whole night kept the decode
// suspended for the full budget, the run came back "clean" with nothing
// usable, and the episode was parked after two such nights. It must not
// consume an attempt.
func TestDetectSeason_RunHeldByPlaybackDoesNotConsumeAnAttempt(t *testing.T) {
	t.Parallel()
	svc, segRepo, epID := heldSeasonService(t, func() bool { return true })

	svc.detectSeason(context.Background(), "season-held")

	_, recorded := segRepo.attempts[string(epID)]
	require.False(t, recorded, "a run held suspended by playback must not park the episode")
}

// The same cut-short run on an idle box is a genuinely slow decode: it still
// consumes exactly one attempt, through the failure path, not as a clean run.
func TestDetectSeason_BudgetSpentWorkingStillConsumesOneAttempt(t *testing.T) {
	t.Parallel()
	svc, segRepo, epID := heldSeasonService(t, func() bool { return false })

	err := svc.detectIntroWithHint(context.Background(), string(epID), nil)
	require.ErrorIs(t, err, errEpisodeBudgetSpent, "a cut-short run without an intro is a spent budget")

	svc.detectSeason(context.Background(), "season-held")
	attempt, recorded := segRepo.attempts[string(epID)]
	require.True(t, recorded)
	assert.Equal(t, 1, attempt.count)
}
