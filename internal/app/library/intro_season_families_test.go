package library

import (
	"context"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

func membersByID(f seasonFamilies) map[string]familyMember {
	m := make(map[string]familyMember, len(f.members))
	for _, x := range f.members {
		m[x.id] = x
	}
	return m
}

func decisionsByID(f seasonFamilies) map[string]familyDecision {
	m := make(map[string]familyDecision, len(f.decisions))
	for _, d := range f.decisions {
		m[d.id] = d
	}
	return m
}

func TestBuildSeasonFamilies_TwoVariantsBothServed(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(21))
	sigA, sigB := noiseFrames(rng, 150), noiseFrames(rng, 150)
	const totalLen = 1000
	want := map[string]struct {
		sig []uint32
		off int
	}{
		"a1": {sigA, 100}, "b1": {sigB, 300}, "a2": {sigA, 420}, "b2": {sigB, 80},
		"a3": {sigA, 250}, "b3": {sigB, 600}, "a4": {sigA, 700}, "b4": {sigB, 150},
	}
	var eps []episodeFP
	for _, id := range []string{"a1", "b1", "a2", "b2", "a3", "b3", "a4", "b4"} {
		eps = append(eps, episodeFP{id: id, fp: embedSignature(rng, want[id].off, want[id].sig, totalLen, 2)})
	}

	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))

	require.Len(t, f.families, 2)
	members := membersByID(f)
	require.Len(t, members, 8)
	familyOf := map[string]int{"a": members["a1"].family, "b": members["b1"].family}
	require.NotEqual(t, familyOf["a"], familyOf["b"])
	for id, w := range want {
		m := members[id]
		require.Equal(t, familyOf[id[:1]], m.family, id)
		require.False(t, m.attached, id)
		require.InDelta(t, w.off, m.offsetFrames, 2, id)
	}
}

// The episode shares only the first 140 frames of a 600-frame intro: below
// SimThreshold against the signature, but every carrier designates the same window.
func TestBuildSeasonFamilies_AttachesThroughCarriers(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(22))
	sig := noiseFrames(rng, 600)
	const totalLen = 1600
	eps := []episodeFP{
		{id: "c1", fp: embedSignature(rng, 100, sig, totalLen, 0)},
		{id: "c2", fp: embedSignature(rng, 400, sig, totalLen, 0)},
		{id: "partial", fp: embedSignature(rng, 520, sig[:140], totalLen, 0)},
		{id: "c3", fp: embedSignature(rng, 250, sig, totalLen, 0)},
		{id: "noise", fp: noiseFrames(rng, totalLen)},
		{id: "c4", fp: embedSignature(rng, 700, sig, totalLen, 0)},
	}
	_, sim := slidingChromaprint(sig, eps[2].fp)
	require.Less(t, sim, 0.65, "fixture: the partial episode must sit under SimThreshold")

	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))

	require.Len(t, f.families, 1)
	m, ok := membersByID(f)["partial"]
	require.True(t, ok, "decisions: %+v", f.decisions)
	require.True(t, m.attached)
	require.Equal(t, 4, m.concordant)
	require.InDelta(t, 520, m.start, 2)
	require.InDelta(t, 660, m.end, 2)
	require.Equal(t, 520, m.offsetFrames)
	require.NotContains(t, membersByID(f), "noise")
}

// Every carrier holds the whole intro, but two of them break the strict run in its
// second piece and two in its first: each pair's longest run with the candidate is a
// different piece, which puts the signature at two places in it. No majority.
func TestBuildSeasonFamilies_DiscordantCarriersDoNotAttach(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(23))
	sig := noiseFrames(rng, 800)
	const totalLen = 1800
	mk := func(off int, breaks ...int) []uint32 {
		fp := embedSignature(rng, off, sig, totalLen, 0)
		for _, b := range breaks {
			fp[off+b] = ^fp[off+b]
		}
		return fp
	}
	cand := noiseFrames(rng, totalLen)
	copy(cand[100:], sig[0:150])    // places the signature at 100
	copy(cand[1000:], sig[300:450]) // places it at 700
	eps := []episodeFP{
		{id: "c1", fp: mk(200, 340, 400)},
		{id: "c2", fp: mk(500, 340, 400)},
		{id: "cand", fp: cand}, // not a first-pass anchor
		{id: "c3", fp: mk(150, 40, 100)},
		{id: "n1", fp: noiseFrames(rng, totalLen)},
		{id: "c4", fp: mk(600, 40, 100)},
		{id: "n2", fp: noiseFrames(rng, totalLen)},
	}

	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))

	require.Len(t, f.families, 1)
	members := membersByID(f)
	require.NotContains(t, members, "cand")
	d := decisionsByID(f)["cand"]
	require.False(t, d.admitted)
	require.Equal(t, "no_concordant_carriers", d.reason)
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		require.Contains(t, members, id)
	}
}

// Three carriers in seven episodes: the old ceil(n/2) floor would have dropped the season.
func TestBuildSeasonFamilies_UnrelatedEpisodeChangesNothing(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(24))
	sig := noiseFrames(rng, 200)
	const totalLen = 1100
	eps := []episodeFP{
		{id: "c1", fp: embedSignature(rng, 120, sig, totalLen, 3)},
		{id: "n1", fp: noiseFrames(rng, totalLen)},
		{id: "c2", fp: embedSignature(rng, 400, sig, totalLen, 3)},
		{id: "n2", fp: noiseFrames(rng, totalLen)},
		{id: "c3", fp: embedSignature(rng, 260, sig, totalLen, 3)},
		{id: "n3", fp: noiseFrames(rng, totalLen)},
	}
	windows := func(eps []episodeFP) map[string][2]int {
		f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))
		require.Len(t, f.families, 1)
		out := map[string][2]int{}
		for _, m := range f.members {
			s, e := extendCarrierWindow(eps, f.families[m.family], clusterCarrier{id: m.id, offsetFrames: m.offsetFrames})
			out[m.id] = [2]int{s, e}
		}
		return out
	}
	before := windows(eps)
	require.Len(t, before, 3)
	after := windows(append(eps, episodeFP{id: "n4", fp: noiseFrames(rng, totalLen)}))
	require.Equal(t, before, after)
}

func TestBuildSeasonFamilies_ShortMotifNeverAFamily(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(25))
	motif := noiseFrames(rng, 100) // < MinRunFrames
	var eps []episodeFP
	for i := range 6 {
		eps = append(eps, episodeFP{id: string(rune('a' + i)), fp: embedSignature(rng, 150+40*i, motif, 900, 0)})
	}
	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))
	require.Empty(t, f.families)
	require.Empty(t, f.members)
}

// A long recurring cue elsewhere in three episodes scores as well as their intro: those
// three get no hint, the two that only carry the intro keep theirs.
func TestBuildSeasonFamilies_CloseRivalFamilyAbstains(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(26))
	intro, cue := noiseFrames(rng, 300), noiseFrames(rng, 400)
	const totalLen = 1800
	both := func(introAt, cueAt int) []uint32 {
		fp := embedSignature(rng, introAt, intro, totalLen, 0)
		copy(fp[cueAt:], cue)
		return fp
	}
	eps := []episodeFP{
		{id: "x1", fp: both(100, 600)},
		{id: "i1", fp: embedSignature(rng, 200, intro, totalLen, 0)},
		{id: "x2", fp: both(300, 1300)},
		{id: "i2", fp: embedSignature(rng, 50, intro, totalLen, 0)},
		{id: "x3", fp: both(0, 900)},
	}

	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))

	require.Len(t, f.families, 2)
	d := decisionsByID(f)
	for _, id := range []string{"x1", "x2", "x3"} {
		require.False(t, d[id].admitted, id)
		require.Equal(t, "conflict", d[id].reason, id)
		require.GreaterOrEqual(t, d[id].rival, 0, id)
	}
	members := membersByID(f)
	require.Len(t, members, 2)
	require.Equal(t, 200, members["i1"].offsetFrames)
	require.Equal(t, 50, members["i2"].offsetFrames)
}

// One carrier also shares the 40 frames before the attached episode's run: the union of
// the carriers' extensions would start there, the served window stays on the median.
func TestMemberWindow_AttachedKeepsMedian(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(28))
	sig := noiseFrames(rng, 600)
	const totalLen = 1600
	c1 := embedSignature(rng, 100, sig, totalLen, 0)
	partial := embedSignature(rng, 520, sig[:140], totalLen, 0)
	copy(partial[480:520], c1[60:100])
	eps := []episodeFP{
		{id: "c1", fp: c1},
		{id: "c2", fp: embedSignature(rng, 400, sig, totalLen, 0)},
		{id: "partial", fp: partial},
		{id: "c3", fp: embedSignature(rng, 250, sig, totalLen, 0)},
		{id: "noise", fp: noiseFrames(rng, totalLen)},
		{id: "c4", fp: embedSignature(rng, 700, sig, totalLen, 0)},
		{id: "noise2", fp: noiseFrames(rng, totalLen)}, // keeps "partial" off the first-pass anchors
	}
	f := buildSeasonFamilies(eps, defaultClusterParams(len(eps)))
	m, ok := membersByID(f)["partial"]
	require.True(t, ok)
	require.True(t, m.attached)

	s, e := memberWindow(eps, f.families[m.family], m)
	require.Equal(t, m.start, s)
	require.Equal(t, m.end, e)
	require.InDelta(t, 520, s, 2)
	c1Off := carrierIndex(f.families[m.family].carriers)["c1"].offsetFrames
	gs, _ := gapRunAtShift(partial, c1, c1Off-m.offsetFrames, seedExtendMaxBits, msToFrames(seedExtendGapSec*1000))
	require.InDelta(t, 480, gs, 2, "fixture: c1 alone proposes an earlier start")
}

// pictureSeason serves fps through clusterSeasonIntro with thumbs answering the picture check.
func pictureSeason(t *testing.T, ids []string, fps map[string][]uint32, thumbs func(path string, startSec, durSec, fps float64) [][]byte) map[string]domainlibrary.MediaSegment {
	t.Helper()
	var siblings []*domainlibrary.MediaItem
	for _, id := range ids {
		siblings = append(siblings, &domainlibrary.MediaItem{
			ID: shared.MediaItemID(id), ParentID: "season-1", Type: domainlibrary.Episode,
			File: &domainlibrary.MediaFile{Path: id},
		})
	}
	svc := NewIntroDetectionService(&fakeSegmentRepo{}, &fakeTrickplayRepo{}, &fakeMediaItemRepo{siblings: siblings},
		&fakeConfigRepo{}, &fakeDetector{thumbs: thumbs}, t.TempDir())
	svc.WithChromaprinter(&fakeChromaprinter{byPath: fps})
	return svc.clusterSeasonIntro(context.Background(), "season-1")
}

// scatteredFamily is a 16s signature at three far-apart starts: an ambiguous profile.
func scatteredFamily(rng *rand.Rand, ids []string, carriers ...string) map[string][]uint32 {
	sig := noiseFrames(rng, 130)
	at := map[string]int{}
	for i, c := range carriers {
		at[c] = 200 + 700*i
	}
	fps := map[string][]uint32{}
	for _, id := range ids {
		if off, ok := at[id]; ok {
			fps[id] = embedSignature(rng, off, sig, 2000, 0)
		} else {
			fps[id] = noiseFrames(rng, 2000)
		}
	}
	return fps
}

func TestClusterSeasonIntro_MinorityAmbiguousFamilyNeedsJudgedPictures(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "n2", "c3", "n3", "n4", "n5"}
	fps := scatteredFamily(rand.New(rand.NewSource(29)), ids, "c1", "c2", "c3")
	var eps []episodeFP
	for _, id := range ids {
		eps = append(eps, episodeFP{id: id, fp: fps[id]})
	}
	require.Len(t, buildSeasonFamilies(eps, defaultClusterParams(len(eps))).members, 3, "fixture: a 3-of-8 family forms")

	require.Empty(t, pictureSeason(t, ids, fps, nil), "no picture decodes: nothing vouches for a minority family")
}

func TestClusterSeasonIntro_MajorityFamilyKeepsWindowsWithoutPictures(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "c3", "n2"}
	fps := scatteredFamily(rand.New(rand.NewSource(29)), ids, "c1", "c2", "c3")

	hints := pictureSeason(t, ids, fps, nil)

	require.Len(t, hints, 3)
	for _, id := range []string{"c1", "c2", "c3"} {
		require.Contains(t, hints, id)
	}
}

// Each B episode shows exactly the pictures of one A episode and none of the other B
// ones: compared across families B would pass, within its own family it is rejected.
func TestClusterSeasonIntro_PictureCheckStaysInsideAFamily(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(30))
	ids := []string{"a1", "b1", "a2", "b2", "a3", "b3"}
	sigA := noiseFrames(rng, 200) // ~25s: never ambiguous
	fps := scatteredFamily(rng, ids, "b1", "b2", "b3")
	for i, id := range []string{"a1", "a2", "a3"} {
		fps[id] = embedSignature(rng, 100+10*i, sigA, 2000, 0)
	}
	image := map[string][]byte{}
	for _, k := range []string{"1", "2", "3"} {
		img := make([]byte, 32*18)
		rng.Read(img)
		image["a"+k], image["b"+k] = img, img
	}
	thumbs := func(path string, _, durSec, fps float64) [][]byte {
		out := make([][]byte, int(durSec*fps))
		for i := range out {
			out[i] = image[path]
		}
		return out
	}

	hints := pictureSeason(t, ids, fps, thumbs)

	for _, id := range []string{"a1", "a2", "a3"} {
		require.Contains(t, hints, id)
	}
	for _, id := range []string{"b1", "b2", "b3"} {
		require.NotContains(t, hints, id)
	}
}

// edgeSeason places sig at offset 300 in every carrier. pre[i] frames of a shared lead-in
// precede it in carrier i and post[i] frames of a shared tail follow it (0: noise).
func edgeSeason(pre, post []int) ([]episodeFP, seasonCluster) {
	rng := rand.New(rand.NewSource(41))
	sig := noiseFrames(rng, 120)
	lead, tail := noiseFrames(rng, 100), noiseFrames(rng, 100)
	var eps []episodeFP
	cl := seasonCluster{sig: sig}
	for i := range pre {
		fp := noiseFrames(rng, 1000)
		copy(fp[300:], sig)
		copy(fp[300-pre[i]:300], lead[100-pre[i]:])
		copy(fp[420:420+post[i]], tail[:post[i]])
		id := string(rune('a' + i))
		eps = append(eps, episodeFP{id: id, fp: fp})
		cl.carriers = append(cl.carriers, clusterCarrier{id: id, offsetFrames: 300})
	}
	return eps, cl
}

func TestExtendCarrierWindow_OneCarrierCannotStretch(t *testing.T) {
	t.Parallel()
	eps, cl := edgeSeason([]int{60, 60, 0, 0, 0}, []int{80, 80, 0, 0, 0})

	s, e := extendCarrierWindow(eps, cl, cl.carriers[0])

	require.Equal(t, 300, s, "only one of four carriers shares the lead-in")
	require.Equal(t, 420, e, "only one of four carriers shares the tail")
}

func TestExtendCarrierWindow_MajorityTakesTheMedian(t *testing.T) {
	t.Parallel()
	eps, cl := edgeSeason([]int{60, 58, 64, 61, 0}, []int{0, 0, 0, 0, 0})

	s, e := extendCarrierWindow(eps, cl, cl.carriers[0])

	// Proposals from b, c, d: 58, 60, 60 frames of lead-in; e proposes none.
	require.Equal(t, 300-60, s)
	require.Equal(t, 420, e)
}

func TestExtendCarrierWindow_EdgesDecidedApart(t *testing.T) {
	t.Parallel()
	eps, cl := edgeSeason([]int{60, 60, 0, 0, 0}, []int{40, 40, 40, 40, 0})

	s, e := extendCarrierWindow(eps, cl, cl.carriers[0])

	require.Equal(t, 300, s, "the lead-in has no majority")
	require.Equal(t, 460, e, "the tail has one")
}

func TestMemberWindow_AttachedFollowsTheMajority(t *testing.T) {
	t.Parallel()
	eps, cl := edgeSeason([]int{0, 0, 0, 0, 30}, []int{40, 40, 40, 40, 40})
	att := familyMember{id: "e", offsetFrames: 300, start: 300, end: 420, attached: true}

	s, e := memberWindow(eps, seasonCluster{sig: cl.sig, carriers: cl.carriers[:4]}, att)

	require.Equal(t, 300, s, "no carrier shares the attached episode's lead-in")
	require.Equal(t, 460, e)
}
