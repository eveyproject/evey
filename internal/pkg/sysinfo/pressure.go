package sysinfo

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// DiskPressure tells background work whether the machine's disks are actually
// under pressure. Yielding to every viewer, whatever the load, suspended all
// background analysis for as long as anyone watched - on disks that sat at a
// few percent busy - and a single stuck viewer suspended it for a night. The
// question it answers instead is the one the yield exists for: would one more
// reader hurt the reads already queued?
//
// It applies DiskSaturated, the same thresholds as the dashboard and the load
// test's verdict, to every whole disk, each against its own quiet wait learned
// from its calm samples. Once a disk saturates the answer stays yes for hold
// after the last saturated sample, so a background process is not stopped and
// resumed on every sample while its own reads tip the disk back and forth.
type DiskPressure struct {
	every time.Duration
	hold  time.Duration

	mu sync.Mutex
	// idleAwait is each disk's quiet read wait, the lowest seen on a calm
	// sample (IdleAwaitCandidate).
	idleAwait map[string]float64
	// until is when the pressure lifts, zero when there is none.
	until time.Time
	// cause names the disk behind the current pressure, for the log line.
	cause string

	now func() time.Time
}

// NewDiskPressure builds a tracker sampling every every and holding a
// saturation for hold after its last sample. Start runs it.
func NewDiskPressure(every, hold time.Duration) *DiskPressure {
	return &DiskPressure{
		every:     every,
		hold:      hold,
		idleAwait: map[string]float64{},
		now:       time.Now,
	}
}

// Start samples until ctx ends. A nil tracker does nothing.
func (p *DiskPressure) Start(ctx context.Context) {
	if p == nil {
		return
	}
	sampler := NewSampler()
	go func() {
		ticker := time.NewTicker(p.every)
		defer ticker.Stop()
		sampler.Collect() // the first window is 500 ms: prime it, judge from the next
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.observe(sampler.Collect())
			}
		}
	}()
}

// Saturated reports whether a disk saturated within the hold window. A nil
// tracker never does.
func (p *DiskPressure) Saturated() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now().Before(p.until)
}

// observe judges one sample and logs the transitions, never each sample.
func (p *DiskPressure) observe(s Stats) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	wasSaturated := now.Before(p.until)
	for _, d := range s.Disks {
		if IdleAwaitCandidate(d.AwaitMs, d.UtilPercent) {
			if cur, ok := p.idleAwait[d.Device]; !ok || d.AwaitMs < cur {
				p.idleAwait[d.Device] = d.AwaitMs
			}
		}
		if DiskSaturated(d.AwaitMs, p.idleAwait[d.Device], d.UtilPercent, s.IOWaitPercent) {
			if !wasSaturated {
				slog.Info("disk pressure: background work yields to playback",
					slog.String("device", d.Device),
					slog.Float64("await_ms", d.AwaitMs),
					slog.Float64("idle_await_ms", p.idleAwait[d.Device]),
					slog.Float64("util_pct", d.UtilPercent),
					slog.Float64("iowait_pct", s.IOWaitPercent))
			}
			p.until = now.Add(p.hold)
			p.cause = d.Device
			wasSaturated = true
		}
	}
	if p.cause != "" && !now.Before(p.until) {
		slog.Info("disk pressure: lifted", slog.String("device", p.cause))
		p.cause = ""
	}
}
