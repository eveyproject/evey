package transcoding

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
)

// modeRunner answers for the mode it is asked to measure. The first bench lasts
// until release is closed or its context ends.
type modeRunner struct {
	*fakeBenchmarkRunner
	release chan struct{}
	mu      sync.Mutex
	prefs   []domaintranscoding.HWPreference
}

func newModeRunner() *modeRunner {
	return &modeRunner{fakeBenchmarkRunner: &fakeBenchmarkRunner{}, release: make(chan struct{})}
}

func (r *modeRunner) Run(ctx context.Context, pref domaintranscoding.HWPreference) (domaintranscoding.EncodeCapability, error) {
	r.mu.Lock()
	r.prefs = append(r.prefs, pref)
	first := len(r.prefs) == 1
	r.mu.Unlock()
	if first {
		select {
		case <-r.release:
		case <-ctx.Done():
		}
	}
	row := domaintranscoding.EncodeCapability{SoftwareMaxHeight: 1080}
	if !pref.DisableHW {
		row.HWMaxHeight, row.HWBackend = 2160, "nvenc"
		if pref.Backend != "" {
			row.HWBackend = pref.Backend
		}
	}
	return row, ctx.Err()
}

// measured lists the mode of every bench started, in order.
func (r *modeRunner) measured() []domaintranscoding.HWMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domaintranscoding.HWMode, 0, len(r.prefs))
	for _, p := range r.prefs {
		switch {
		case p.DisableHW:
			out = append(out, domaintranscoding.HWModeOff)
		case p.Backend != "":
			out = append(out, domaintranscoding.HWMode(p.Backend))
		default:
			out = append(out, domaintranscoding.HWModeAuto)
		}
	}
	return out
}

// startBench boots a host without a row and holds its first bench in flight.
func startBench(t *testing.T, from domaintranscoding.HWMode, run func(*CalibrationService) error) (*CalibrationService, *modeRunner, *fakeCapabilityRepo, <-chan error) {
	t.Helper()
	repo, runner := &fakeCapabilityRepo{}, newModeRunner()
	svc := newIdleHostCalibrationService(repo, runner, nil, WithHWMode(from))
	require.NoError(t, svc.EnsureCalibrated(context.Background()))
	done := make(chan error, 1)
	go func() { done <- run(svc) }()
	require.Eventually(t, func() bool { return len(runner.measured()) == 1 }, 10*time.Second, time.Millisecond)
	return svc, runner, repo, done
}

func automaticBench(s *CalibrationService) error {
	s.BenchWhenOpportune(context.Background())
	return nil
}

func adminBench(s *CalibrationService) error { return s.Recalibrate(context.Background()) }

// A mode saved while a bench runs is measured, whoever started that bench: the
// row ends up describing the mode in force, not the one the bench began with.
func TestCalibration_ModeChangeDuringABenchIsMeasured(t *testing.T) {
	const (
		off  = domaintranscoding.HWModeOff
		auto = domaintranscoding.HWModeAuto
		qsv  = domaintranscoding.HWModeQSV
	)
	for _, starter := range []struct {
		name  string
		bench func(*CalibrationService) error
	}{
		{"automatic", automaticBench},
		{"admin", adminBench},
	} {
		for _, tc := range []struct {
			name     string
			from, to domaintranscoding.HWMode
			backend  string
		}{
			{"auto to off", auto, off, ""},
			{"off to auto", off, auto, "nvenc"},
			{"auto to a backend", auto, qsv, "qsv"},
		} {
			t.Run(starter.name+"/"+tc.name, func(t *testing.T) {
				svc, runner, repo, done := startBench(t, tc.from, starter.bench)
				require.NoError(t, svc.SetHWMode(context.Background(), tc.to))
				<-done

				assert.Equal(t, tc.to, svc.HWMode())
				assert.Equal(t, []domaintranscoding.HWMode{tc.from, tc.to}, runner.measured())
				require.NotNil(t, repo.stored)
				assert.Equal(t, tc.backend, repo.stored.HWBackend)
				assert.Equal(t, tc.backend, svc.Current().HWBackend)
				assert.Equal(t, CalibrationStatus{State: "calibrated"}, svc.Status())
				assert.False(t, svc.BenchWhenOpportune(context.Background()), "nothing left to measure")
			})
		}
	}
}

// Changes that follow one another end on the last mode, measured once.
func TestCalibration_ModeChangesInARowEndOnTheLast(t *testing.T) {
	svc, runner, repo, done := startBench(t, domaintranscoding.HWModeAuto, automaticBench)
	var wg sync.WaitGroup
	for _, m := range []domaintranscoding.HWMode{domaintranscoding.HWModeOff, domaintranscoding.HWModeQSV} {
		wg.Go(func() { assert.NoError(t, svc.SetHWMode(context.Background(), m)) })
		require.Eventually(t, func() bool { return svc.HWMode() == m }, 10*time.Second, time.Millisecond)
	}
	wg.Wait()
	<-done

	measured := runner.measured()
	assert.Equal(t, domaintranscoding.HWModeQSV, measured[len(measured)-1])
	n := 0
	for _, m := range measured {
		if m == domaintranscoding.HWModeQSV {
			n++
		}
	}
	assert.Equal(t, 1, n, "measured: %v", measured)
	assert.Equal(t, "qsv", repo.stored.HWBackend)
	assert.Equal(t, CalibrationStatus{State: "calibrated"}, svc.Status())
}

// A mode change refused because someone is watching stays due and is measured
// at the next idle window; the outdated bench is stopped all the same.
func TestCalibration_ModeChangeWhileStreamingStaysDue(t *testing.T) {
	svc, runner, repo, done := startBench(t, domaintranscoding.HWModeAuto, automaticBench)
	var mu sync.Mutex
	streams := 1
	svc.SetActiveStreamChecker(func() int { mu.Lock(); defer mu.Unlock(); return streams })
	require.ErrorIs(t, svc.SetHWMode(context.Background(), domaintranscoding.HWModeOff), ErrBenchmarkBusyTranscoding)
	<-done
	assert.Nil(t, repo.stored, "the row of a mode no longer in force is not written")
	assert.Equal(t, CalibrationStatus{State: "pending", Reason: "hw mode changed"}, svc.Status())
	assert.False(t, svc.BenchWhenOpportune(context.Background()))

	mu.Lock()
	streams = 0
	mu.Unlock()
	assert.True(t, svc.BenchWhenOpportune(context.Background()), "at once, without a cooldown")
	assert.Equal(t, []domaintranscoding.HWMode{domaintranscoding.HWModeAuto, domaintranscoding.HWModeOff}, runner.measured())
	assert.Empty(t, repo.stored.HWBackend)
}

// Saving the mode already in force, or recalibrating, leaves the bench in
// flight alone: it measures that very mode.
func TestCalibration_SameModeLeavesTheBenchAlone(t *testing.T) {
	svc, runner, repo, done := startBench(t, domaintranscoding.HWModeNVENC, automaticBench)
	require.ErrorIs(t, svc.SetHWMode(context.Background(), domaintranscoding.HWModeNVENC), ErrBenchmarkBusy)
	require.ErrorIs(t, svc.Recalibrate(context.Background()), ErrBenchmarkBusy)
	close(runner.release)
	<-done
	assert.Len(t, runner.measured(), 1)
	assert.Equal(t, "nvenc", repo.stored.HWBackend)
	assert.Equal(t, "calibrated", svc.Status().State)
}
