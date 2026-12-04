package offlineaudio

import (
	"math"

	"github.com/gravity-zero/ac3go/ac3"
)

// ac3go folds a multichannel programme to stereo with every coefficient
// divided by their sum, so that all channels at full scale together still fit:
// 1/2.414 for a 5.1 at the usual levels, 7.65 dB down. A film mixed around
// -28 LUFS then leaves a phone near -36, a whisper next to anything mastered
// for stereo. The worst case that division guards against almost never
// happens: channels do not peak together.
//
// downmixMakeup gives that division back, and softLimit takes care of the
// rare frame that would then pass full scale.

const levelMinus3dB = 0.70710678

// downmixMakeup returns the sum ac3go divided the stereo downmix by, for the
// programme this header codes: 1 when nothing is folded.
func downmixMakeup(h *ac3.Header) float32 {
	cmix := h.CenterMixLevel()
	smix := h.SurroundMixLevel()
	switch h.Acmod {
	case ac3.Acmod3F:
		return 1 + cmix
	case ac3.Acmod2F1R:
		return 1 + smix*levelMinus3dB
	case ac3.Acmod3F1R:
		return 1 + cmix + smix*levelMinus3dB
	case ac3.Acmod2F2R:
		return 1 + smix
	case ac3.Acmod3F2R:
		return 1 + cmix + smix
	}
	return 1
}

// limitKnee is where softLimit starts bending, 1 dB under full scale;
// limitCeiling is what it never passes (the curve rounds to 1 in float32).
const (
	limitKnee    = 0.891
	limitCeiling = 0.9999
)

// softLimit is the identity under the knee and bends what is above it so the
// result never reaches full scale: no state, so nothing pumps, and a sample
// under the knee is untouched.
func softLimit(v float32) float32 {
	a := v
	if a < 0 {
		a = -a
	}
	if a <= limitKnee {
		return v
	}
	out := limitKnee + (1-limitKnee)*float32(math.Tanh(float64((a-limitKnee)/(1-limitKnee))))
	if out > limitCeiling {
		out = limitCeiling
	}
	if v < 0 {
		return -out
	}
	return out
}
