package library

import (
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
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
