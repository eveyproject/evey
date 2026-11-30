package library

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// errEpisodeBudgetSpent: the episode used its whole detection budget of working
// time. It wraps context.DeadlineExceeded so failureConsumesAttempt counts it:
// a decode that slow reproduces on the same file.
var errEpisodeBudgetSpent = fmt.Errorf("intro detection: episode budget spent: %w", context.DeadlineExceeded)

// errEpisodeHeldBusy: the wall-clock cap ran out while the box kept the
// background decode suspended for playback. Not the episode's fault, so it
// never consumes an attempt; the next sweep runs it again.
var errEpisodeHeldBusy = errors.New("intro detection: episode held suspended by playback past its wall-clock cap")

// introDetectionEpisodeWallCap bounds how long one episode may hold its
// concurrency slot while its budget clock is stopped by playback, so a
// session that never ends cannot pin the slot forever.
const introDetectionEpisodeWallCap = 6 * time.Hour

// introDetectionBudgetPoll is how often the budget clock samples busy().
const introDetectionBudgetPoll = time.Second

// withEpisodeBudget returns a context that ends once budget of NON-busy time
// has elapsed (cause errEpisodeBudgetSpent) or wallCap of wall time
// (cause errEpisodeHeldBusy). busy is the same predicate that SIGSTOPs the
// detection's ffmpeg: time spent suspended must not be charged to the
// episode, or a long playback spends the whole budget on a frozen decode and
// the episode is parked as undetectable. With busy == nil every second counts.
func withEpisodeBudget(parent context.Context, budget, wallCap, poll time.Duration, busy func() bool) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	if busy == nil {
		tctx, tcancel := context.WithTimeoutCause(ctx, budget, errEpisodeBudgetSpent)
		return tctx, func() {
			tcancel()
			cancel(context.Canceled)
		}
	}
	go func() {
		ticker := time.NewTicker(poll)
		defer ticker.Stop()
		start := time.Now()
		last := start
		var active time.Duration
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				now := time.Now()
				if !busy() {
					active += now.Sub(last)
				}
				last = now
				switch {
				case active >= budget:
					cancel(errEpisodeBudgetSpent)
					return
				case now.Sub(start) >= wallCap:
					cancel(errEpisodeHeldBusy)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
}

// episodeBudgetCause reports why the episode's budget context ended, when it
// was the budget itself (spent, or held busy past the wall cap) and not the
// caller: nil otherwise.
func episodeBudgetCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, errEpisodeBudgetSpent) || errors.Is(cause, errEpisodeHeldBusy) {
		return cause
	}
	return nil
}
