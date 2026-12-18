package library

import (
	"math"
	"math/bits"
	"slices"
	"sort"
)

// Picture anchor: where a season's title card sits, from keyframes alone.
//
// Some intros are a short title card (10 s or so) whose music changes from one
// episode to the next: no audio signature long enough to stand out recurs, so
// the season pass finds no family. The card itself does recur - the same
// picture, at a different time in each episode. The middle of the frame is
// compared, not the whole of it: a title is set over a background that moves,
// and the text in the middle is what stays.
//
// Keyframes only, read through the container's index: a decoder never runs over
// the frames between them. Their spacing (a couple of seconds on the files this
// was measured on) still lands two or more of them inside a card.
//
// A channel's card ("X presents") is the same picture in every show of that
// channel, so it would pass as an intro of each of them. A frame that recurs in
// episodes of other series is masked before the anchor is kept: a title belongs
// to its show. Episodes are counted, not series: a library may hold a single
// other show of that channel.

// Card fingerprint geometry and the grid the episodes are compared on.
const (
	cardFrameSide = 32 // gray frame side as decoded
	cardCropLo    = 8  // the middle half of the frame: [8, 24) on both axes
	cardCropHi    = 24
	cardGridMs    = 500 // keyframes are held on a 2 per second grid
)

// Anchor thresholds, from the measurement this pass was built on (eight
// seasons: two whose intro is a short card, four with a known intro, a show
// with no intro and one with a content warning).
const (
	cardMaxBits    = 10 // a frame matches another within this many of 63 bits: at 16, ordinary scenes of two episodes matched and were anchored
	cardRefMaxBits = 10 // a frame recurs in another show only when this close: at 16, any white text on black matched
	cardMinStd     = 8  // a frame flatter than this (black, a fade) matches everything and is ignored
	cardMinRunGrid = 8  // shortest shared run: 4 s
	cardGapGrid    = 2  // missed grid slots tolerated inside a run
	cardMinVotes   = 2  // other episodes that must agree on an episode's window
	cardRefMinEps  = 2  // episodes of other series a frame must recur in to be a channel card
	cardMinStartMs = 20_000
)

// cardFrames is one episode's keyframes over the analysed window: their times,
// the fingerprint of the middle of each, and whether that middle has enough
// detail to compare.
type cardFrames struct {
	ptsMs       []int64
	hashes      []uint64
	informative []bool
}

// cardDCT is the 32-point DCT-II basis, rows by frequency.
var cardDCT = func() [cardFrameSide][cardFrameSide]float64 {
	var m [cardFrameSide][cardFrameSide]float64
	for u := range cardFrameSide {
		for x := range cardFrameSide {
			m[u][x] = math.Cos(math.Pi * float64(2*x+1) * float64(u) / (2 * cardFrameSide))
		}
	}
	return m
}()

// cardHash fingerprints the middle of a 32x32 gray frame: the middle half is
// scaled back up to 32x32, its 8x8 lowest frequencies are kept without the DC
// term, and each is one bit against their median. It also returns the middle's
// standard deviation.
func cardHash(frame []byte) (uint64, float64) {
	if len(frame) < cardFrameSide*cardFrameSide {
		return 0, 0
	}
	var px [cardFrameSide][cardFrameSide]float64
	var sum, sq float64
	n := 0
	for y := range cardFrameSide {
		sy := cardCropLo + y*(cardCropHi-cardCropLo)/cardFrameSide
		for x := range cardFrameSide {
			sx := cardCropLo + x*(cardCropHi-cardCropLo)/cardFrameSide
			v := float64(frame[sy*cardFrameSide+sx])
			px[y][x] = v
		}
	}
	for y := cardCropLo; y < cardCropHi; y++ {
		for x := cardCropLo; x < cardCropHi; x++ {
			v := float64(frame[y*cardFrameSide+x])
			sum += v
			sq += v * v
			n++
		}
	}
	mean := sum / float64(n)
	std := math.Sqrt(max(0, sq/float64(n)-mean*mean))

	// rows then columns, only the 8 lowest frequencies of each are needed
	var rows [cardFrameSide][8]float64
	for y := range cardFrameSide {
		for u := range 8 {
			var acc float64
			for x := range cardFrameSide {
				acc += cardDCT[u][x] * px[y][x]
			}
			rows[y][u] = acc
		}
	}
	coef := make([]float64, 0, 63)
	for v := range 8 {
		for u := range 8 {
			if u == 0 && v == 0 {
				continue
			}
			var acc float64
			for y := range cardFrameSide {
				acc += cardDCT[v][y] * rows[y][u]
			}
			coef = append(coef, acc)
		}
	}
	sorted := slices.Clone(coef)
	slices.Sort(sorted)
	median := sorted[len(sorted)/2]
	var h uint64
	for i, c := range coef {
		if c > median {
			h |= 1 << uint(i)
		}
	}
	return h, std
}

// newCardFrames fingerprints decoded frames with their times.
func newCardFrames(ptsMs []int64, frames [][]byte) cardFrames {
	n := min(len(ptsMs), len(frames))
	cf := cardFrames{ptsMs: make([]int64, 0, n), hashes: make([]uint64, 0, n), informative: make([]bool, 0, n)}
	for i := range n {
		h, std := cardHash(frames[i])
		cf.ptsMs = append(cf.ptsMs, ptsMs[i])
		cf.hashes = append(cf.hashes, h)
		cf.informative = append(cf.informative, std >= cardMinStd)
	}
	return cf
}

// cardGrid holds each keyframe until the next one on a regular grid over
// [0, windowMs): two episodes whose keyframes fall at different times still
// line up slot for slot.
type cardGrid struct {
	baseMs      int64 // time of the first keyframe, slot 0
	hashes      []uint64
	informative []bool
}

func (cf cardFrames) grid(windowMs int64) cardGrid {
	slots := int(windowMs / cardGridMs)
	g := cardGrid{hashes: make([]uint64, slots), informative: make([]bool, slots)}
	if len(cf.ptsMs) == 0 {
		return g
	}
	base := cf.ptsMs[0]
	g.baseMs = base
	k := 0
	for s := range slots {
		t := base + int64(s)*cardGridMs
		for k+1 < len(cf.ptsMs) && cf.ptsMs[k+1] <= t {
			k++
		}
		g.hashes[s] = cf.hashes[k]
		g.informative[s] = cf.informative[k]
	}
	return g
}

// cardRun is a run of slots one episode shares with another: [aStart, aEnd) in
// the first, starting at bStart in the second.
type cardRun struct {
	aStart, aEnd, bStart int
}

func (r cardRun) length() int { return r.aEnd - r.aStart }

// longestCardRun is the longest diagonal run of matching informative slots
// between a and b, tolerating cardGapGrid missed slots. A run that starts before
// minA in a is not a candidate: the logo every episode opens on would otherwise
// be the longest thing two episodes share, and hide the title further in.
func longestCardRun(a, b cardGrid, minA int) cardRun {
	var best cardRun
	keep := func(start, last, d int) {
		if start >= minA && last+1-start > best.length() {
			best = cardRun{aStart: start, aEnd: last + 1, bStart: start + d}
		}
	}
	na, nb := len(a.hashes), len(b.hashes)
	for d := -na + 1; d < nb; d++ { // b index = a index + d
		lo := max(0, -d)
		hi := min(na, nb-d)
		start, last := -1, -1
		for i := lo; i < hi; i++ {
			j := i + d
			if !a.informative[i] || !b.informative[j] || bits.OnesCount64(a.hashes[i]^b.hashes[j]) > cardMaxBits {
				continue
			}
			if start >= 0 && i-last <= cardGapGrid+1 {
				last = i
				continue
			}
			if start >= 0 {
				keep(start, last, d)
			}
			start, last = i, i
		}
		if start >= 0 {
			keep(start, last, d)
		}
	}
	return best
}

// cardWindow is an episode's best card window in grid slots, how many other
// episodes put it there, and for each of them how far into it the same card sits
// (its time there minus the time here).
type cardWindow struct {
	start, end int
	votes      int
	voters     map[string]int64
}

// seasonCardWindows compares every target episode with every other episode of
// the season and keeps, for each target, the window most of them agree on, among
// the windows that start minStartMs or later in the target.
func seasonCardWindows(grids map[string]cardGrid, targets []string, minStartMs int64) map[string]cardWindow {
	ids := make([]string, 0, len(grids))
	for id := range grids {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make(map[string]cardWindow, len(targets))
	for _, t := range targets {
		g, ok := grids[t]
		if !ok {
			continue
		}
		// first slot whose time is minStartMs or later
		minSlot := int(max(0, minStartMs-g.baseMs+cardGridMs-1) / cardGridMs)
		type win struct {
			start, end int
			other      string
			offsetMs   int64
		}
		var wins []win
		for _, o := range ids {
			if o == t {
				continue
			}
			r := longestCardRun(g, grids[o], minSlot)
			if r.length() >= cardMinRunGrid {
				off := grids[o].baseMs + int64(r.bStart)*cardGridMs - (g.baseMs + int64(r.aStart)*cardGridMs)
				wins = append(wins, win{start: r.aStart, end: r.aEnd, other: o, offsetMs: off})
			}
		}
		var best cardWindow
		for _, w := range wins {
			voters := map[string]int64{}
			for _, o := range wins {
				if overlapAtLeastHalf(w.start, w.end, o.start, o.end) {
					voters[o.other] = o.offsetMs
				}
			}
			if len(voters) > best.votes {
				best = cardWindow{start: w.start, end: w.end, votes: len(voters), voters: voters}
			}
		}
		if best.votes > 0 {
			out[t] = best
		}
	}
	return out
}

func overlapAtLeastHalf(s1, e1, s2, e2 int) bool {
	ov := min(e1, e2) - max(s1, s2)
	return ov > 0 && 2*ov > min(e1-s1, e2-s2)
}

// cardReference is the keyframes of other series, grouped by series, that a
// channel card is looked for in.
type cardReference map[string][]cardFrames

// maskChannelCards narrows w to its longest stretch of slots that do not recur
// in cardRefMinEps episodes of other series. ok is false when nothing long
// enough is left.
func maskChannelCards(g cardGrid, w cardWindow, ref cardReference) (cardWindow, bool) {
	masked := make([]bool, w.end-w.start)
	for k := range masked {
		i := w.start + k
		if !g.informative[i] {
			continue
		}
		seen := 0
		for _, eps := range ref {
			for _, cf := range eps {
				if episodeHasFrame(cf, g.hashes[i]) {
					seen++
				}
			}
		}
		masked[k] = seen >= cardRefMinEps
	}
	bestS, bestE, runS := 0, 0, -1
	for k := 0; k <= len(masked); k++ {
		if k < len(masked) && !masked[k] {
			if runS < 0 {
				runS = k
			}
			continue
		}
		if runS >= 0 && k-runS > bestE-bestS {
			bestS, bestE = runS, k
		}
		runS = -1
	}
	if bestE-bestS < cardMinRunGrid {
		return cardWindow{}, false
	}
	return cardWindow{start: w.start + bestS, end: w.start + bestE, votes: w.votes, voters: w.voters}, true
}

func episodeHasFrame(cf cardFrames, h uint64) bool {
	for i, o := range cf.hashes {
		if cf.informative[i] && bits.OnesCount64(h^o) <= cardRefMaxBits {
			return true
		}
	}
	return false
}

// cardAnchor is an episode's card window, how many other episodes agree on it,
// and where the same card sits in each of them (its time there minus the time
// here).
type cardAnchor struct {
	startMs, endMs int64
	votes          int
	voters         map[string]int64
}

// pictureAnchors returns each target's card window in milliseconds from the
// start of its keyframes: agreed by enough other episodes, cleared of channel
// cards, starting past the opening seconds (a content warning, a logo) and
// before maxStartMs.
func pictureAnchors(frames map[string]cardFrames, targets []string, ref cardReference, windowMs, maxStartMs int64) map[string]cardAnchor {
	grids := make(map[string]cardGrid, len(frames))
	for id, cf := range frames {
		grids[id] = cf.grid(windowMs)
	}
	out := map[string]cardAnchor{}
	for id, agreed := range seasonCardWindows(grids, targets, cardMinStartMs) {
		if agreed.votes < cardMinVotes {
			continue
		}
		w, ok := maskChannelCards(grids[id], agreed, ref)
		if !ok {
			continue
		}
		base := grids[id].baseMs
		startMs := base + int64(w.start)*cardGridMs
		if startMs < cardMinStartMs || (maxStartMs > 0 && startMs > maxStartMs) {
			continue
		}
		out[id] = cardAnchor{startMs: startMs, endMs: base + int64(w.end)*cardGridMs, votes: w.votes, voters: w.voters}
	}
	return out
}
