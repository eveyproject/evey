package sysinfo

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func pressureAt(start time.Time) (*DiskPressure, *time.Time) {
	now := start
	p := NewDiskPressure(5*time.Second, 30*time.Second)
	p.now = func() time.Time { return now }
	return p, &now
}

func disk(dev string, awaitMs, utilPct float64) DiskIO {
	return DiskIO{Device: dev, AwaitMs: awaitMs, UtilPercent: utilPct}
}

// Viewers on disks that sit at a few percent busy are no reason to stop the
// background work: the production disks spend 95 % of the viewing minutes
// under 9 ms of read wait and 4 % busy.
func TestDiskPressure_ACalmDiskIsNoPressure(t *testing.T) {
	p, _ := pressureAt(time.Unix(1000, 0))
	p.observe(Stats{Disks: []DiskIO{disk("sda", 8, 4), disk("sdc", 3, 1)}})
	assert.False(t, p.Saturated())
}

// A disk past the shared saturation thresholds is pressure, and it holds for
// the hold window after its last saturated sample, so a background process is
// not stopped and resumed on every sample.
func TestDiskPressure_SaturationHoldsThenLifts(t *testing.T) {
	p, now := pressureAt(time.Unix(1000, 0))
	p.observe(Stats{Disks: []DiskIO{disk("sda", 4, 5)}}) // quiet wait learned: 4 ms
	p.observe(Stats{Disks: []DiskIO{disk("sda", 60, 70), disk("sdc", 3, 1)}})
	assert.True(t, p.Saturated(), "one saturated disk is pressure")

	*now = now.Add(10 * time.Second)
	p.observe(Stats{Disks: []DiskIO{disk("sda", 6, 8)}})
	assert.True(t, p.Saturated(), "inside the hold window after the last saturated sample")

	*now = now.Add(25 * time.Second)
	p.observe(Stats{Disks: []DiskIO{disk("sda", 6, 8)}})
	assert.False(t, p.Saturated(), "past the hold window with calm samples")
}

// A slow disk is judged against its own quiet wait (a VM's waits include the
// host's queue): 30 ms is calm for a disk that idles at 20 ms, saturated for
// one that idles at 4 ms.
func TestDiskPressure_EachDiskAgainstItsOwnQuietWait(t *testing.T) {
	p, _ := pressureAt(time.Unix(1000, 0))
	p.observe(Stats{Disks: []DiskIO{disk("slow", 20, 5), disk("fast", 4, 5)}})
	p.observe(Stats{Disks: []DiskIO{disk("slow", 30, 40)}})
	assert.False(t, p.Saturated(), "30 ms on a disk idling at 20 ms is under 2.5x its quiet wait")
	p.observe(Stats{Disks: []DiskIO{disk("fast", 30, 40)}})
	assert.True(t, p.Saturated(), "30 ms on a disk idling at 4 ms is saturated")
}

// A long wait with neither a busy disk nor CPUs waiting on it is one slow
// request, not saturation.
func TestDiskPressure_ALongWaitAloneIsNotSaturation(t *testing.T) {
	p, _ := pressureAt(time.Unix(1000, 0))
	p.observe(Stats{Disks: []DiskIO{disk("sda", 4, 5)}})
	p.observe(Stats{Disks: []DiskIO{disk("sda", 200, 2)}, IOWaitPercent: 1})
	assert.False(t, p.Saturated())
	p.observe(Stats{Disks: []DiskIO{disk("sda", 200, 2)}, IOWaitPercent: 30})
	assert.True(t, p.Saturated(), "the CPUs waiting on it corroborate")
}

func TestDiskPressure_NilNeverSaturates(t *testing.T) {
	var p *DiskPressure
	p.Start(t.Context())
	assert.False(t, p.Saturated())
}
