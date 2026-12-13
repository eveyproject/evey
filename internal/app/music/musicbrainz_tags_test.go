package music

import (
	"testing"

	"github.com/dhowden/tag"
	"github.com/stretchr/testify/assert"
)

// fakeTags is the part of a file's tags the MusicBrainz reader looks at.
type fakeTags struct {
	tag.Metadata
	format tag.Format
	raw    map[string]interface{}
}

func (f fakeTags) Format() tag.Format          { return f.format }
func (f fakeTags) Raw() map[string]interface{} { return f.raw }

const (
	tagRG  = "f5093c06-23e3-404f-aeaa-40f72885ee3a"
	tagRel = "0b6b4ba0-d36f-47bd-b4ea-6a5b91842d29"
)

// A release group is read as one, never taken from the release (album id),
// the recording or the track: those name other MusicBrainz entities.
func TestMusicBrainzIDs_ReadsEachEntityFromItsOwnTag(t *testing.T) {
	vorbis := fakeTags{format: tag.VORBIS, raw: map[string]interface{}{
		"musicbrainz_releasegroupid": tagRG,
		"musicbrainz_albumid":        tagRel,
		"musicbrainz_trackid":        "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
	}}
	rg, release := musicBrainzIDs(vorbis)
	assert.Equal(t, tagRG, rg)
	assert.Equal(t, tagRel, release)

	id3 := fakeTags{format: tag.ID3v2_4, raw: map[string]interface{}{
		"TXXX":   &tag.Comm{Description: "MusicBrainz Release Group Id", Text: " " + tagRG + " "},
		"TXXX_0": &tag.Comm{Description: "MusicBrainz Album Id", Text: tagRel},
	}}
	rg, release = musicBrainzIDs(id3)
	assert.Equal(t, tagRG, rg)
	assert.Equal(t, tagRel, release)
}

// Only the release id: the release group stays unknown rather than borrowed.
func TestMusicBrainzIDs_NoReleaseGroupTagIsNoReleaseGroup(t *testing.T) {
	rg, release := musicBrainzIDs(fakeTags{format: tag.VORBIS, raw: map[string]interface{}{"musicbrainz_albumid": tagRel}})
	assert.Empty(t, rg)
	assert.Equal(t, tagRel, release)
}

// A tag that is no MusicBrainz id is dropped; an upper-cased one is kept.
func TestMusicBrainzIDs_MalformedIsDroppedUpperCaseKept(t *testing.T) {
	rg, release := musicBrainzIDs(fakeTags{format: tag.VORBIS, raw: map[string]interface{}{
		"musicbrainz_releasegroupid": "F5093C06-23E3-404F-AEAA-40F72885EE3A",
		"musicbrainz_albumid":        "not-an-id",
	}})
	assert.Equal(t, tagRG, rg)
	assert.Empty(t, release)
}
