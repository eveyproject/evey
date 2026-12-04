package offlineaudio

import (
	"math"
	"testing"

	"github.com/gravity-zero/ac3go/ac3"
)

func TestDownmixMakeupGivesBackTheDivision(t *testing.T) {
	// 3/2 at the usual levels: the 1/2.414 the spec calls the worst case.
	h := ac3.Header{Acmod: ac3.Acmod3F2R, HasCmixlev: true, HasSurmixlev: true}
	want := 1 + h.CenterMixLevel() + h.SurroundMixLevel()
	if got := downmixMakeup(&h); got != want || got < 2 {
		t.Fatalf("3/2 makeup = %v, want %v (above 2)", got, want)
	}
	for _, acmod := range []uint8{ac3.AcmodStereo, ac3.AcmodMono, ac3.AcmodDualMono} {
		h := ac3.Header{Acmod: acmod}
		if got := downmixMakeup(&h); got != 1 {
			t.Fatalf("acmod %d: makeup = %v, nothing is folded there", acmod, got)
		}
	}
}

func TestSoftLimitLeavesTheSignalAloneUnderTheKnee(t *testing.T) {
	for _, v := range []float32{0, 0.1, -0.5, limitKnee, -limitKnee} {
		if got := softLimit(v); got != v {
			t.Fatalf("softLimit(%v) = %v, want it untouched", v, got)
		}
	}
}

func TestSoftLimitNeverReachesFullScaleAndKeepsOrder(t *testing.T) {
	prev := float32(limitKnee)
	for v := float32(limitKnee) + 0.01; v < 6; v += 0.01 {
		got := softLimit(v)
		if got >= 1 || got < prev {
			t.Fatalf("softLimit(%v) = %v (previous %v): must grow and stay under 1", v, got, prev)
		}
		if neg := softLimit(-v); neg != -got {
			t.Fatalf("softLimit(%v) = %v, want the mirror of %v", -v, neg, got)
		}
		prev = got
	}
}

// A 5.1 folded to stereo came out 7.65 dB under the same mix left
// undivided: the makeup must bring a quiet passage back by exactly that.
func TestAppendStereoS16AppliesTheMakeup(t *testing.T) {
	l := []float32{0.1, -0.2}
	r := []float32{0.05, 0.3}
	plain := appendStereoS16(nil, l, r, 1)
	loud := appendStereoS16(nil, l, r, 2.414)
	sample := func(b []byte, i int) float64 { return float64(int16(uint16(b[i*2]) | uint16(b[i*2+1])<<8)) }
	for i := range 4 {
		ratio := sample(loud, i) / sample(plain, i)
		if math.Abs(ratio-2.414) > 0.01 {
			t.Fatalf("sample %d: ratio %v, want 2.414", i, ratio)
		}
	}
}
