package main

import "testing"

type fakeCounts struct{ sessions, playing int }

func (f fakeCounts) ActiveSessionCount() int  { return f.sessions }
func (f fakeCounts) ActivePlaybackCount() int { return f.playing }

type fakePressure bool

func (f fakePressure) Saturated() bool { return bool(f) }

func TestBackgroundYield(t *testing.T) {
	cases := []struct {
		name      string
		counts    fakeCounts
		saturated bool
		want      int
	}{
		{"nobody watching", fakeCounts{}, true, 0},
		{"direct play or mkvgo on calm disks: no yield", fakeCounts{playing: 2}, false, 0},
		{"direct play or mkvgo on a saturated disk: yield", fakeCounts{playing: 2}, true, 2},
		{"an encode in progress takes the CPU: yield, calm disks or not", fakeCounts{sessions: 1, playing: 3}, false, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := backgroundYield{counts: tc.counts, disk: fakePressure(tc.saturated)}.ActivePlaybackCount()
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
