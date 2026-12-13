package mediarequest_test

import (
	"testing"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
)

const albumID = "f5093c06-23e3-404f-aeaa-40f72885ee3a"

func TestProviderFits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mt           mediarequest.MediaType
		provider, id string
		fits         bool
	}{
		{mediarequest.MediaTypeMovie, "", "", true},
		{mediarequest.MediaTypeMusic, "", "", true},
		{mediarequest.MediaTypeMovie, "tmdb", "603", true},
		{mediarequest.MediaTypeTV, "tmdb", "1396", true},
		{mediarequest.MediaTypeMovie, "imdb", "tt0133093", true},
		{mediarequest.MediaTypeTV, "tvmaze", "169", true},
		{mediarequest.MediaTypeMusic, "musicbrainz", albumID, true},

		{mediarequest.MediaTypeMusic, "tmdb", "123", false},
		{mediarequest.MediaTypeMusic, "imdb", "tt0133093", false},
		{mediarequest.MediaTypeMusic, "musicbrainz", "123", false},
		{mediarequest.MediaTypeMovie, "musicbrainz", albumID, false},
		{mediarequest.MediaTypeTV, "musicbrainz", albumID, false},
		{mediarequest.MediaTypeMovie, "tmdb", albumID, false},
		{mediarequest.MediaTypeMovie, "imdb", "603", false},
		{mediarequest.MediaTypeMovie, "tmdb", "", true},
		{mediarequest.MediaTypeTV, "", "1399", true},
		{mediarequest.MediaTypeMusic, "tmdb", "", false},
		{mediarequest.MediaType("book"), "tmdb", "603", false},
	} {
		if got := mediarequest.ProviderFits(c.mt, c.provider, c.id); got != c.fits {
			t.Errorf("ProviderFits(%s, %q, %q) = %v, want %v", c.mt, c.provider, c.id, got, c.fits)
		}
	}
}

// A request stored before the rule (music carrying tmdb:123) shows no id at
// all: none of its consumers is handed a film's id for an album.
func TestRequestIdentity_HidesAPairThatDoesNotFit(t *testing.T) {
	t.Parallel()
	r := &mediarequest.Request{MediaType: mediarequest.MediaTypeMusic, Provider: "tmdb", ProviderID: "123"}
	if p, id := r.Identity(); p != "" || id != "" {
		t.Fatalf("identity %q:%q, want none", p, id)
	}
	r = &mediarequest.Request{MediaType: mediarequest.MediaTypeMovie, Provider: "tmdb"}
	if p, id := r.Identity(); p != "" || id != "" {
		t.Fatalf("half a reference gave %q:%q", p, id)
	}
	r = &mediarequest.Request{MediaType: mediarequest.MediaTypeMusic, Provider: "musicbrainz", ProviderID: albumID}
	if p, id := r.Identity(); p != "musicbrainz" || id != albumID {
		t.Fatalf("identity %q:%q", p, id)
	}
}
