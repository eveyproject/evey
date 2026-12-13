package music

// ReleaseTrack is what the library knows of one track of a MusicBrainz release
// group, read from the file's tags.
type ReleaseTrack struct {
	// ReleaseGroupID is the album as MusicBrainz groups its editions; it is
	// the id a music request names.
	ReleaseGroupID string
	// ReleaseID is the edition (MusicBrainz release); "" when not tagged.
	ReleaseID   string
	AlbumFolder string
	DiscNumber  int
	DiscTotal   int
	TrackNumber int
	TrackTotal  int
}

// CompleteReleaseGroups returns the release groups the library holds in full:
// one of their editions has every track of every disc, as the tags count
// them. An edition is a tagged release, or a folder when the release is not
// tagged, so one release split over a folder per disc is still one edition,
// while two partial editions never add up. An edition whose tags do not give
// the number of tracks, or the number of discs when there are several, is
// never complete: a wrong "available" is worse than a late one.
func CompleteReleaseGroups(tracks []ReleaseTrack) map[string]bool {
	type edition struct{ group, key string }
	editions := map[edition][]ReleaseTrack{}
	for _, t := range tracks {
		if t.ReleaseGroupID == "" {
			continue
		}
		key := "release:" + t.ReleaseID
		if t.ReleaseID == "" {
			key = "folder:" + t.AlbumFolder
		}
		e := edition{t.ReleaseGroupID, key}
		editions[e] = append(editions[e], t)
	}
	out := map[string]bool{}
	for e, ts := range editions {
		if editionComplete(ts) {
			out[e.group] = true
		}
	}
	return out
}

func editionComplete(ts []ReleaseTrack) bool {
	discs := 0
	for _, t := range ts {
		discs = max(discs, t.DiscTotal)
	}
	if discs == 0 {
		for _, t := range ts {
			if t.DiscNumber > 1 {
				return false
			}
		}
		discs = 1
	}
	for d := 1; d <= discs; d++ {
		total := 0
		present := map[int]bool{}
		for _, t := range ts {
			if max(t.DiscNumber, 1) != d {
				continue
			}
			total = max(total, t.TrackTotal)
			present[t.TrackNumber] = true
		}
		if total == 0 {
			return false
		}
		for n := 1; n <= total; n++ {
			if !present[n] {
				return false
			}
		}
	}
	return true
}
