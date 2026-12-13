package music_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/eveyproject/evey/internal/domain/music"
)

const (
	rgA = "11111111-1111-1111-1111-111111111111"
	rgB = "22222222-2222-2222-2222-222222222222"
	rel = "33333333-3333-3333-3333-333333333333"
)

// tracks returns the tracks 1..n of disc d out of total tracks and discs.
func tracks(rg, release, folder string, d, discs, total int, numbers ...int) []music.ReleaseTrack {
	out := make([]music.ReleaseTrack, 0, len(numbers))
	for _, n := range numbers {
		out = append(out, music.ReleaseTrack{ReleaseGroupID: rg, ReleaseID: release, AlbumFolder: folder,
			DiscNumber: d, DiscTotal: discs, TrackNumber: n, TrackTotal: total})
	}
	return out
}

func TestCompleteReleaseGroups_EveryTrackOfOneEdition(t *testing.T) {
	got := music.CompleteReleaseGroups(tracks(rgA, rel, "/m/a", 1, 1, 3, 1, 2, 3))
	assert.Equal(t, map[string]bool{rgA: true}, got)
}

// A download still running holds part of the album: it is not available yet.
func TestCompleteReleaseGroups_MissingTrackIsPartial(t *testing.T) {
	assert.Empty(t, music.CompleteReleaseGroups(tracks(rgA, rel, "/m/a", 1, 1, 3, 1, 3)))
}

// Without the number of tracks the album has, nothing proves it complete.
func TestCompleteReleaseGroups_UnknownTotalIsNotComplete(t *testing.T) {
	assert.Empty(t, music.CompleteReleaseGroups(tracks(rgA, rel, "/m/a", 1, 1, 0, 1, 2, 3)))
}

// Two discs, one missing: partial. Both, each in its own folder of the same
// release: complete.
func TestCompleteReleaseGroups_EveryDiscOfTheRelease(t *testing.T) {
	disc1 := tracks(rgA, rel, "/m/a/CD1", 1, 2, 2, 1, 2)
	assert.Empty(t, music.CompleteReleaseGroups(disc1))
	both := append(disc1, tracks(rgA, rel, "/m/a/CD2", 2, 2, 3, 1, 2, 3)...)
	assert.Equal(t, map[string]bool{rgA: true}, music.CompleteReleaseGroups(both))
}

// Disc numbers past 1 with no disc total leave the album unproven.
func TestCompleteReleaseGroups_UnknownDiscTotalWithSeveralDiscs(t *testing.T) {
	ts := append(tracks(rgA, rel, "/m/a", 1, 0, 1, 1), tracks(rgA, rel, "/m/a", 2, 0, 1, 1)...)
	assert.Empty(t, music.CompleteReleaseGroups(ts))
}

// A single disc numbered 0 (no disc tag) counts as disc 1.
func TestCompleteReleaseGroups_NoDiscTagIsOneDisc(t *testing.T) {
	assert.Equal(t, map[string]bool{rgA: true}, music.CompleteReleaseGroups(tracks(rgA, "", "/m/a", 0, 0, 2, 1, 2)))
}

// Two partial editions of one release group never add up to a complete one.
func TestCompleteReleaseGroups_EditionsDoNotAddUp(t *testing.T) {
	ts := append(tracks(rgA, "", "/m/standard", 1, 1, 2, 1), tracks(rgA, "", "/m/deluxe", 1, 1, 2, 2)...)
	assert.Empty(t, music.CompleteReleaseGroups(ts))
}

// One complete edition is enough, and another release group is judged apart.
func TestCompleteReleaseGroups_OneCompleteEditionIsEnough(t *testing.T) {
	ts := append(tracks(rgA, "", "/m/standard", 1, 1, 2, 1), tracks(rgA, "", "/m/deluxe", 1, 1, 2, 1, 2)...)
	ts = append(ts, tracks(rgB, "", "/m/b", 1, 1, 2, 2)...)
	assert.Equal(t, map[string]bool{rgA: true}, music.CompleteReleaseGroups(ts))
}

// A track without a release group id says nothing about any request.
func TestCompleteReleaseGroups_UntaggedTracksAreIgnored(t *testing.T) {
	assert.Empty(t, music.CompleteReleaseGroups(tracks("", "", "/m/a", 1, 1, 1, 1)))
}
