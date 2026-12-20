package library

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cardTestFrame is a detailed 32x32 gray picture, the same for the same seed.
func cardTestFrame(seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	f := make([]byte, cardFrameSide*cardFrameSide)
	for i := range f {
		f[i] = byte(r.IntN(256))
	}
	return f
}

// cardTestEpisode is an episode with a keyframe every 2 s over the card window:
// its own pictures, and the picture of each (atMs, seed) card from atMs for durMs.
type cardAt struct {
	atMs, durMs int64
	seed        uint64
}

func cardTestEpisode(own uint64, cards ...cardAt) cardFrames {
	var pts []int64
	var frames [][]byte
	for t := int64(0); t < cardWindowSec*1000; t += 2000 {
		f := cardTestFrame(own<<32 | uint64(t))
		for _, c := range cards {
			if t >= c.atMs && t < c.atMs+c.durMs {
				f = cardTestFrame(c.seed)
			}
		}
		pts = append(pts, t)
		frames = append(frames, f)
	}
	return newCardFrames(pts, frames)
}

func TestCardHash_SamePictureSameHashFlatPictureNotInformative(t *testing.T) {
	a, stdA := cardHash(cardTestFrame(7))
	b, _ := cardHash(cardTestFrame(7))
	c, _ := cardHash(cardTestFrame(8))
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, c)
	assert.GreaterOrEqual(t, stdA, float64(cardMinStd))

	flat := make([]byte, cardFrameSide*cardFrameSide)
	_, std := cardHash(flat)
	assert.Less(t, std, float64(cardMinStd), "a black frame matches everything and must not be compared")
}

// A title card at a different time in each episode is found in each of them.
func TestPictureAnchors_FindTheSeasonCardAtEachEpisodesOwnTime(t *testing.T) {
	const title = 1000
	at := map[string]int64{"e1": 62_000, "e2": 122_000, "e3": 230_000, "e4": 334_000}
	frames := map[string]cardFrames{}
	for i, id := range []string{"e1", "e2", "e3", "e4"} {
		frames[id] = cardTestEpisode(uint64(i+1), cardAt{atMs: at[id], durMs: 10_000, seed: title})
	}
	got := pictureAnchors(frames, []string{"e1", "e2", "e3", "e4"}, nil, cardWindowSec*1000, 660_000)
	require.Len(t, got, 4)
	for id, w := range got {
		assert.InDelta(t, at[id], w.startMs, 2000, id)
		assert.InDelta(t, at[id]+10_000, w.endMs, 2000, id)
	}
}

// A card in the opening seconds (a content warning, a logo) is not an intro.
func TestPictureAnchors_IgnoreACardInTheOpeningSeconds(t *testing.T) {
	frames := map[string]cardFrames{}
	for i, id := range []string{"e1", "e2", "e3"} {
		frames[id] = cardTestEpisode(uint64(i+1), cardAt{atMs: 4000, durMs: 8000, seed: 55})
	}
	assert.Empty(t, pictureAnchors(frames, []string{"e1", "e2", "e3"}, nil, cardWindowSec*1000, 660_000))
}

// A channel card is the same picture in other shows: masked when it recurs in
// two episodes of other series, even of a single show, kept when one shares it.
func TestPictureAnchors_MaskAChannelCardOtherSeriesShare(t *testing.T) {
	const channel = 77
	frames := map[string]cardFrames{}
	for i, id := range []string{"e1", "e2", "e3"} {
		frames[id] = cardTestEpisode(uint64(i+1), cardAt{atMs: 60_000, durMs: 8000, seed: channel})
	}
	other := func(own uint64) []cardFrames {
		return []cardFrames{cardTestEpisode(own, cardAt{atMs: 30_000, durMs: 8000, seed: channel})}
	}
	twoShows := cardReference{"s1": other(91), "s2": other(92)}
	assert.Empty(t, pictureAnchors(frames, []string{"e1", "e2", "e3"}, twoShows, cardWindowSec*1000, 660_000))

	oneShowTwoEps := cardReference{"s1": append(other(91), other(93)...)}
	assert.Empty(t, pictureAnchors(frames, []string{"e1", "e2", "e3"}, oneShowTwoEps, cardWindowSec*1000, 660_000))

	oneEpisode := cardReference{"s1": other(91)}
	assert.Len(t, pictureAnchors(frames, []string{"e1", "e2", "e3"}, oneEpisode, cardWindowSec*1000, 660_000), 3)
}

// The channel card is cut off and the title right after it is kept.
func TestPictureAnchors_KeepTheTitleThatFollowsAChannelCard(t *testing.T) {
	const channel, title = 77, 1000
	frames := map[string]cardFrames{}
	for i, id := range []string{"e1", "e2", "e3"} {
		frames[id] = cardTestEpisode(uint64(i+1),
			cardAt{atMs: 70_000, durMs: 6000, seed: channel}, cardAt{atMs: 76_000, durMs: 10_000, seed: title})
	}
	ref := cardReference{
		"s1": {cardTestEpisode(91, cardAt{atMs: 30_000, durMs: 6000, seed: channel})},
		"s2": {cardTestEpisode(92, cardAt{atMs: 40_000, durMs: 6000, seed: channel})},
	}
	got := pictureAnchors(frames, []string{"e1", "e2", "e3"}, ref, cardWindowSec*1000, 660_000)
	require.Len(t, got, 3)
	assert.InDelta(t, 76_000, got["e1"].startMs, 2000)
}

// One other episode is not a season: the card must be agreed by two.
func TestPictureAnchors_NeedTwoOtherEpisodesToAgree(t *testing.T) {
	frames := map[string]cardFrames{
		"e1": cardTestEpisode(1, cardAt{atMs: 60_000, durMs: 10_000, seed: 5}),
		"e2": cardTestEpisode(2, cardAt{atMs: 90_000, durMs: 10_000, seed: 5}),
		"e3": cardTestEpisode(3),
	}
	assert.Empty(t, pictureAnchors(frames, []string{"e1", "e2", "e3"}, nil, cardWindowSec*1000, 660_000))
}

// audioTestFP is a Chromaprint-like stream: each episode's own sound, and the
// theme's frames (seed) over [atMs, atMs+durMs).
func audioTestFP(own uint64, atMs, durMs int64, seed uint64) []uint32 {
	n := msToFrames(720_000)
	fp := make([]uint32, n)
	r := rand.New(rand.NewPCG(own, own+1))
	for i := range fp {
		fp[i] = r.Uint32()
	}
	theme := rand.New(rand.NewPCG(seed, seed+1))
	for i := msToFrames(atMs); i < msToFrames(atMs+durMs) && i < n; i++ {
		fp[i] = theme.Uint32()
	}
	return fp
}

// The sound shared around the card sets the edges: here the theme starts 3 s
// before the card and ends 4 s after it in every episode.
func TestPictureAudioBounds_TheSharedSoundSetsTheEdges(t *testing.T) {
	card := map[string]int64{"e1": 60_000, "e2": 120_000, "e3": 200_000}
	var eps []episodeFP
	anchors := map[string]cardAnchor{}
	for i, id := range []string{"e1", "e2", "e3"} {
		eps = append(eps, episodeFP{id: id, fp: audioTestFP(uint64(i+10), card[id]-3000, 17_000, 42)})
		anchors[id] = cardAnchor{startMs: card[id], endMs: card[id] + 10_000}
	}
	bounds, settled := pictureAudioBounds(eps, anchors)
	for id, b := range bounds {
		assert.InDelta(t, card[id]-3000, b[0], 300, id)
		assert.InDelta(t, card[id]+14_000, b[1], 300, id)
		assert.True(t, settled[id], id)
	}
}

// No shared sound: the card is the window, and the pictures are left to widen it.
func TestPictureAudioBounds_NoSharedSoundKeepsTheCard(t *testing.T) {
	var eps []episodeFP
	anchors := map[string]cardAnchor{}
	for i, id := range []string{"e1", "e2", "e3"} {
		eps = append(eps, episodeFP{id: id, fp: audioTestFP(uint64(i+10), 0, 0, 0)})
		anchors[id] = cardAnchor{startMs: int64(i+1) * 60_000, endMs: int64(i+1)*60_000 + 10_000}
	}
	bounds, settled := pictureAudioBounds(eps, anchors)
	for id, b := range bounds {
		assert.Equal(t, [2]int64{anchors[id].startMs, anchors[id].endMs}, b, id)
		assert.False(t, settled[id], id)
	}
}

// cardTestHashEpisode is an episode whose keyframes carry given fingerprints: its
// own everywhere, and card from atMs for 10 s.
func cardTestHashEpisode(own uint64, atMs int64, card uint64) cardFrames {
	r := rand.New(rand.NewPCG(own, own^0x9e3779b97f4a7c15))
	var cf cardFrames
	for t := int64(0); t < cardWindowSec*1000; t += 2000 {
		h := r.Uint64() >> 1
		if t >= atMs && t < atMs+10_000 {
			h = card
		}
		cf.ptsMs = append(cf.ptsMs, t)
		cf.hashes = append(cf.hashes, h)
		cf.informative = append(cf.informative, true)
	}
	return cf
}

// Two scenes that only look alike (the same framing, a dark room) differ by more
// bits than two copies of a title card: they are not anchored.
func TestPictureAnchors_ALooseResemblanceIsNotACard(t *testing.T) {
	const base = uint64(0x2f5a_91c3_7e04_b6d8) >> 1
	ids := []string{"e1", "e2", "e3", "e4"}
	episodes := func(bitsPerEpisode int) map[string]cardFrames {
		frames := map[string]cardFrames{}
		for i, id := range ids {
			h := base
			for b := range bitsPerEpisode {
				h ^= 1 << uint(i*8+b) // each episode flips its own bits
			}
			frames[id] = cardTestHashEpisode(uint64(i+1), 120_000+int64(i)*60_000, h)
		}
		return frames
	}
	// 7 bits each: any two episodes are 14 bits apart
	assert.Empty(t, pictureAnchors(episodes(7), ids, nil, cardWindowSec*1000, 660_000))
	// 3 bits each: 6 bits apart, the same card through two encodes
	assert.Len(t, pictureAnchors(episodes(3), ids, nil, cardWindowSec*1000, 660_000), 4)
}

// Every episode opens on the same logo, longer than the title: the title further
// in is still the card the season agrees on.
func TestPictureAnchors_AnOpeningLogoDoesNotHideTheTitle(t *testing.T) {
	const logo, title = 3000, 1000
	at := map[string]int64{"e1": 62_000, "e2": 122_000, "e3": 230_000, "e4": 334_000}
	frames := map[string]cardFrames{}
	var ids []string
	own := uint64(1)
	for id, ms := range at {
		frames[id] = cardTestEpisode(own, cardAt{2_000, 8_000, logo}, cardAt{ms, 6_000, title})
		ids = append(ids, id)
		own++
	}
	anchors := pictureAnchors(frames, ids, nil, cardWindowSec*1000, 0)
	require.Len(t, anchors, len(at))
	for id, ms := range at {
		assert.Equal(t, ms, anchors[id].startMs, id)
		assert.Equal(t, ms+6_000, anchors[id].endMs, id)
	}
}
