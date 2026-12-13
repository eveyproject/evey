package library

import (
	"context"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// Three of five usable fingerprints carry the family, but the season has eight
// episodes: three fingerprints failed. Against the season it is a minority.
func TestClusterSeasonIntro_MinorityCountsEpisodesWithoutFingerprint(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "e1", "c3", "e2", "n2", "e3"}
	fps := scatteredFamily(rand.New(rand.NewSource(29)), []string{"c1", "n1", "c2", "c3", "n2"}, "c1", "c2", "c3")

	require.Empty(t, pictureSeason(t, ids, fps, nil), "3 of 8 episodes is a minority, whatever failed to fingerprint")
}

// Two recurring passages always 500 frames apart in every carrier: a constant shift,
// yet distinct audio. They stay two families.
func TestKeepDistinctFamilies_ConstantShiftFarApartStaysDistinct(t *testing.T) {
	t.Parallel()
	a := seasonCluster{sig: make([]uint32, 130)}
	b := seasonCluster{sig: make([]uint32, 130)}
	for i, off := range []int{40, 300, 120, 700} {
		id := string(rune('a' + i))
		a.carriers = append(a.carriers, clusterCarrier{id: id, offsetFrames: off})
		b.carriers = append(b.carriers, clusterCarrier{id: id, offsetFrames: off + 500})
	}

	require.Len(t, keepDistinctFamilies([]seasonCluster{a}, []seasonCluster{b}), 2)
}

// The next piece of one intro, found from another anchor, still merges.
func TestKeepDistinctFamilies_AdjacentPieceMerges(t *testing.T) {
	t.Parallel()
	a := seasonCluster{sig: make([]uint32, 130)}
	b := seasonCluster{sig: make([]uint32, 120)}
	for i, off := range []int{40, 300, 120, 700} {
		id := string(rune('a' + i))
		a.carriers = append(a.carriers, clusterCarrier{id: id, offsetFrames: off})
		b.carriers = append(b.carriers, clusterCarrier{id: id, offsetFrames: off + 135})
	}

	require.Len(t, keepDistinctFamilies([]seasonCluster{a}, []seasonCluster{b}), 1)
}

// The episode shares three disjoint pieces of the signature, at one placement, each
// with a different pair of carriers: five identical alignments, but no two runs agree
// on the same audio beyond a pair, so no majority.
func TestAttachToFamily_DisjointFragmentsAreNoConsensus(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(43))
	sig := noiseFrames(rng, 600)
	pieces := [][2]int{{0, 150}, {220, 370}, {440, 590}}
	ep := noiseFrames(rng, 2000)
	for _, pc := range pieces {
		copy(ep[300+pc[0]:300+pc[1]], sig[pc[0]:pc[1]])
	}
	keep := []int{0, 0, 1, 1, 2} // the only piece each carrier shares
	f := seasonCluster{sig: sig}
	byID := map[string][]uint32{}
	for i, k := range keep {
		fp := noiseFrames(rng, 2000)
		pc := pieces[k]
		copy(fp[100+pc[0]:100+pc[1]], sig[pc[0]:pc[1]])
		id := string(rune('a' + i))
		byID[id] = fp
		f.carriers = append(f.carriers, clusterCarrier{id: id, offsetFrames: 100})
	}

	_, ok := attachToFamily(episodeFP{id: "x", fp: ep}, f, byID, defaultClusterParams(6))

	require.False(t, ok)
}

// The same episode with a majority sharing one piece is attached on that piece.
func TestAttachToFamily_MajorityOnOnePieceAttaches(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(43))
	sig := noiseFrames(rng, 600)
	ep := noiseFrames(rng, 2000)
	copy(ep[300:450], sig[0:150])
	f := seasonCluster{sig: sig}
	byID := map[string][]uint32{}
	for i := range 5 {
		fp := noiseFrames(rng, 2000)
		if i < 3 {
			copy(fp[100:250], sig[0:150])
		}
		id := string(rune('a' + i))
		byID[id] = fp
		f.carriers = append(f.carriers, clusterCarrier{id: id, offsetFrames: 100})
	}

	m, ok := attachToFamily(episodeFP{id: "x", fp: ep}, f, byID, defaultClusterParams(6))

	require.True(t, ok)
	require.Equal(t, 3, m.concordant)
	require.InDelta(t, 300, m.start, 2)
	require.InDelta(t, 450, m.end, 2)
}

// twoFamiliesOn places episode x in families A and B at the given offsets and scores.
func twoFamiliesOn(offA, offB int, simA, simB float64) seasonFamilies {
	sig := make([]uint32, 130)
	return seasonFamilies{families: []seasonCluster{
		{sig: sig, carriers: []clusterCarrier{{id: "x", offsetFrames: offA, sim: simA}}},
		{sig: sig, carriers: []clusterCarrier{{id: "x", offsetFrames: offB, sim: simB}}},
	}}
}

// Windows sharing 5 of 130 frames point at different audio: close scores abstain.
func TestAssignFamilies_MarginalOverlapStillConflicts(t *testing.T) {
	t.Parallel()
	out := twoFamiliesOn(100, 225, 0.80, 0.79)

	assignFamilies([]episodeFP{{id: "x", fp: make([]uint32, 1000)}}, &out, defaultClusterParams(1))

	require.Empty(t, out.members)
	require.Equal(t, "conflict", out.decisions[0].reason)
}

// Two views of mostly the same window are no conflict.
func TestAssignFamilies_LargeOverlapIsNoConflict(t *testing.T) {
	t.Parallel()
	out := twoFamiliesOn(100, 120, 0.80, 0.79)

	assignFamilies([]episodeFP{{id: "x", fp: make([]uint32, 1000)}}, &out, defaultClusterParams(1))

	require.Len(t, out.members, 1)
	require.Equal(t, 0, out.members[0].family)
}

// Two of the four compared carriers extend the start by 12 frames, two do not: a tie,
// and a carrier that keeps the edge is no vote for moving it.
func TestExtendCarrierWindow_KeptEdgeIsNoVoteForExtension(t *testing.T) {
	t.Parallel()
	eps, cl := edgeSeason([]int{12, 12, 12, 0, 0}, []int{0, 0, 0, 0, 0})

	s, e := extendCarrierWindow(eps, cl, cl.carriers[2])

	require.Equal(t, 300, s)
	require.Equal(t, 420, e)
}

// Every candidate episode gets one final outcome, decided after the start cap and the
// picture check, with the bounds actually served.
func TestClusterSeasonOutcomes_OnePerEpisodeAfterFiltering(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "e1", "c3", "n2", "c4"}
	rng := rand.New(rand.NewSource(47))
	sig := noiseFrames(rng, 200)
	fps := map[string][]uint32{}
	for i, id := range []string{"c1", "c2", "c3", "c4"} {
		fps[id] = embedSignature(rng, 100+10*i, sig, 2000, 0)
	}
	fps["n1"], fps["n2"] = noiseFrames(rng, 2000), noiseFrames(rng, 2000)
	var siblings []*domainlibrary.MediaItem
	for _, id := range ids {
		siblings = append(siblings, &domainlibrary.MediaItem{ID: shared.MediaItemID(id), ParentID: "season-1",
			Type: domainlibrary.Episode, File: &domainlibrary.MediaFile{Path: id}})
	}
	svc := NewIntroDetectionService(&fakeSegmentRepo{}, &fakeTrickplayRepo{}, &fakeMediaItemRepo{siblings: siblings},
		&fakeConfigRepo{}, &fakeDetector{}, t.TempDir())
	svc.WithChromaprinter(&fakeChromaprinter{byPath: fps})

	hints, outcomes := svc.clusterSeasonOutcomes(context.Background(), "season-1")

	byID := map[string]seasonOutcome{}
	for _, o := range outcomes {
		byID[o.id] = o
	}
	require.Len(t, byID, len(ids))
	require.Equal(t, "no_fingerprint", byID["e1"].reason)
	require.False(t, byID["n1"].served)
	require.Equal(t, "no_concordant_carriers", byID["n1"].reason)
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		o := byID[id]
		require.True(t, o.served, id)
		require.Equal(t, "carrier", o.reason)
		require.Equal(t, hints[id].StartMs, o.startMs)
		require.Equal(t, hints[id].EndMs, o.endMs)
	}
}

func TestClusterSeasonOutcomes_PictureDropKeepsItsReason(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "n2", "c3", "n3", "n4", "n5"}
	fps := scatteredFamily(rand.New(rand.NewSource(29)), ids, "c1", "c2", "c3")
	var siblings []*domainlibrary.MediaItem
	for _, id := range ids {
		siblings = append(siblings, &domainlibrary.MediaItem{ID: shared.MediaItemID(id), ParentID: "season-1",
			Type: domainlibrary.Episode, File: &domainlibrary.MediaFile{Path: id}})
	}
	svc := NewIntroDetectionService(&fakeSegmentRepo{}, &fakeTrickplayRepo{}, &fakeMediaItemRepo{siblings: siblings},
		&fakeConfigRepo{}, &fakeDetector{}, t.TempDir())
	svc.WithChromaprinter(&fakeChromaprinter{byPath: fps})

	hints, outcomes := svc.clusterSeasonOutcomes(context.Background(), "season-1")

	require.Empty(t, hints)
	for _, o := range outcomes {
		if o.id == "c1" || o.id == "c2" || o.id == "c3" {
			require.False(t, o.served)
			require.Equal(t, dropPicturesUnjudged, o.reason, o.id)
		}
	}
}

// The five first-pass anchors (0, 2, 4, 6, 8) all carry intro A: intro B, carried by the
// four other episodes, is found only by the second pass.
func TestBuildSeasonFamilies_SecondPassFindsWhatAnchorsMissed(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(53))
	sigA, sigB := noiseFrames(rng, 150), noiseFrames(rng, 150)
	var eps []episodeFP
	for i := range 9 {
		sig := sigA
		if i%2 == 1 {
			sig = sigB
		}
		eps = append(eps, episodeFP{id: string(rune('a' + i)), fp: embedSignature(rng, 100+20*i, sig, 2000, 0)})
	}
	require.Equal(t, []int{0, 2, 4, 6, 8}, chooseAnchorIndices(9, defaultClusterParams(9).MaxAnchors), "fixture")

	f := buildSeasonFamilies(eps, defaultClusterParams(9))

	m := membersByID(f)
	require.Len(t, f.families, 2)
	for _, id := range []string{"b", "d", "f", "h"} {
		require.Contains(t, m, id)
		require.NotEqual(t, m["a"].family, m[id].family)
	}
}

// Exactly half of the representatives agreeing is no majority.
func TestAttachToFamily_HalfIsNoMajority(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(59))
	sig := noiseFrames(rng, 300)
	ep := embedSignature(rng, 300, sig, 2000, 0)
	f := seasonCluster{sig: sig}
	byID := map[string][]uint32{}
	for i := range 4 {
		fp := noiseFrames(rng, 2000)
		if i < 2 {
			copy(fp[100:], sig)
		}
		id := string(rune('a' + i))
		byID[id] = fp
		f.carriers = append(f.carriers, clusterCarrier{id: id, offsetFrames: 100})
	}

	_, ok := attachToFamily(episodeFP{id: "x", fp: ep}, f, byID, defaultClusterParams(5))

	require.False(t, ok)
}

// Two families placing the episode apart with equal scores: a tie abstains.
func TestAssignFamilies_EqualScoresAbstain(t *testing.T) {
	t.Parallel()
	out := twoFamiliesOn(100, 600, 0.80, 0.80)

	assignFamilies([]episodeFP{{id: "x", fp: make([]uint32, 1000)}}, &out, defaultClusterParams(1))

	require.Empty(t, out.members)
	require.Equal(t, "conflict", out.decisions[0].reason)
}

// Proposals exactly edgeAgreeToleranceFrames apart agree; one frame more and they do not.
func TestAgreedEdge_ToleranceIsInclusive(t *testing.T) {
	t.Parallel()
	tol := edgeAgreeToleranceFrames

	require.Equal(t, 100+tol, agreedEdge([]int{100, 100 + tol, 100 + tol}, 4, 500))
	require.Equal(t, 500, agreedEdge([]int{100, 101 + tol, 101 + tol}, 4, 500), "two of four is no majority")
	require.Equal(t, 500, agreedEdge([]int{100, 100}, 4, 500), "exactly half is no majority")
}

// No picture detector at all: a minority ambiguous family serves nothing, a majority
// family keeps its windows.
func TestClusterSeasonIntro_NilDetector(t *testing.T) {
	t.Parallel()
	serve := func(ids []string, fps map[string][]uint32) map[string]domainlibrary.MediaSegment {
		var siblings []*domainlibrary.MediaItem
		for _, id := range ids {
			siblings = append(siblings, &domainlibrary.MediaItem{ID: shared.MediaItemID(id), ParentID: "season-1",
				Type: domainlibrary.Episode, File: &domainlibrary.MediaFile{Path: id}})
		}
		svc := NewIntroDetectionService(&fakeSegmentRepo{}, &fakeTrickplayRepo{}, &fakeMediaItemRepo{siblings: siblings},
			&fakeConfigRepo{}, nil, t.TempDir())
		svc.WithChromaprinter(&fakeChromaprinter{byPath: fps})
		return svc.clusterSeasonIntro(context.Background(), "season-1")
	}
	minority := []string{"c1", "n1", "c2", "n2", "c3", "n3", "n4", "n5"}
	require.Empty(t, serve(minority, scatteredFamily(rand.New(rand.NewSource(29)), minority, "c1", "c2", "c3")))

	majority := []string{"c1", "n1", "c2", "c3", "n2"}
	require.Len(t, serve(majority, scatteredFamily(rand.New(rand.NewSource(29)), majority, "c1", "c2", "c3")), 3)
}

// Two carriers whose runs meet on a single frame, [700,820) and [819,939), and a third
// that shares nothing are no majority: one common frame is no common audio.
func TestAttachToFamily_OneSharedFrameIsNoConsensus(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(61))
	sig := noiseFrames(rng, 239)
	ep := noiseFrames(rng, 2000)
	copy(ep[700:939], sig)
	f := seasonCluster{sig: sig}
	byID := map[string][]uint32{}
	pieces := [][2]int{{0, 120}, {119, 239}, {0, 0}}
	for i, pc := range pieces {
		fp := noiseFrames(rng, 2000)
		copy(fp[100+pc[0]:100+pc[1]], sig[pc[0]:pc[1]])
		id := string(rune('a' + i))
		byID[id] = fp
		f.carriers = append(f.carriers, clusterCarrier{id: id, offsetFrames: 100})
	}

	_, ok := attachToFamily(episodeFP{id: "x", fp: ep}, f, byID, defaultClusterParams(3))

	require.False(t, ok)
}

// Runs that share half of their audio, [700,820) and [760,880), are still a majority.
func TestAttachToFamily_HalfSharedRunsAttach(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(61))
	sig := noiseFrames(rng, 180)
	ep := noiseFrames(rng, 2000)
	copy(ep[700:880], sig)
	f := seasonCluster{sig: sig}
	byID := map[string][]uint32{}
	pieces := [][2]int{{0, 120}, {60, 180}, {0, 0}}
	for i, pc := range pieces {
		fp := noiseFrames(rng, 2000)
		copy(fp[100+pc[0]:100+pc[1]], sig[pc[0]:pc[1]])
		id := string(rune('a' + i))
		byID[id] = fp
		f.carriers = append(f.carriers, clusterCarrier{id: id, offsetFrames: 100})
	}

	m, ok := attachToFamily(episodeFP{id: "x", fp: ep}, f, byID, defaultClusterParams(3))

	require.True(t, ok)
	require.Equal(t, 2, m.concordant)
}

// A minority family whose carriers sit at 200, 5450 and 5580 frames is ambiguous. The
// start cap drops the two deep ones, but the family stays ambiguous: the episode left
// is served only on judged pictures, and here there are none.
func TestClusterSeasonIntro_StartCapKeepsTheFamilyAmbiguous(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "n1", "c2", "n2", "c3", "n3", "n4", "n5"}
	rng := rand.New(rand.NewSource(67))
	sig := noiseFrames(rng, 130)
	at := map[string]int{"c1": 200, "c2": 5450, "c3": 5580}
	fps := map[string][]uint32{}
	for _, id := range ids {
		if off, ok := at[id]; ok {
			fps[id] = embedSignature(rng, off, sig, 6000, 0)
		} else {
			fps[id] = noiseFrames(rng, 6000)
		}
	}
	var eps []episodeFP
	for _, id := range ids {
		eps = append(eps, episodeFP{id: id, fp: fps[id]})
	}
	require.Len(t, buildSeasonFamilies(eps, defaultClusterParams(len(eps))).members, 3, "fixture: a 3-of-8 family forms")

	require.Empty(t, pictureSeason(t, ids, fps, nil))
}

// The same family with every carrier under the cap and a majority of the season is
// served without pictures, as before.
func TestClusterSeasonIntro_MajorityFamilyUnderTheCapIsServed(t *testing.T) {
	t.Parallel()
	ids := []string{"c1", "c2", "c3", "c4", "c5", "n1", "n2", "n3"}
	rng := rand.New(rand.NewSource(67))
	sig := noiseFrames(rng, 130)
	fps := map[string][]uint32{}
	for i, id := range ids {
		if i < 5 {
			fps[id] = embedSignature(rng, 200+700*i, sig, 6000, 0)
		} else {
			fps[id] = noiseFrames(rng, 6000)
		}
	}

	require.Len(t, pictureSeason(t, ids, fps, nil), 5)
}
