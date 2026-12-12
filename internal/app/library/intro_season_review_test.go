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
