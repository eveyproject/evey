package musicbrainz_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/musicbrainz"
)

// jpegOfSize forges a real JPEG of the requested dimensions: the fetcher reads
// the header to rule out scans that are not square covers, so bogus bytes
// would test nothing.
func jpegOfSize(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

type stubAPIs struct {
	// searchResults: release-groups returned by MusicBrainz.
	searchResults []map[string]any
	// releases: editions returned for the release-group.
	releases []map[string]any
	// art: CAA path -> served image. Any absent path answers 404.
	art map[string][]byte

	artRequests []string
}

func (s *stubAPIs) serve(t *testing.T) (mbURL, caaURL string) {
	t.Helper()
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/release-group"):
			_ = json.NewEncoder(w).Encode(map[string]any{"release-groups": s.searchResults})
		case strings.HasPrefix(r.URL.Path, "/release"):
			_ = json.NewEncoder(w).Encode(map[string]any{"releases": s.releases})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mb.Close)

	caa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.artRequests = append(s.artRequests, r.URL.Path)
		img, ok := s.art[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(img)
	}))
	t.Cleanup(caa.Close)
	return mb.URL, caa.URL
}

func newFetcher(t *testing.T, s *stubAPIs) *musicbrainz.AlbumArtFetcher {
	t.Helper()
	mbURL, caaURL := s.serve(t)
	f := musicbrainz.NewAlbumArtFetcher(nil)
	f.SetBaseURLsForTest(mbURL, caaURL)
	return f
}

func releaseGroup(id, title, artist string) map[string]any {
	return map[string]any{
		"id": id, "title": title,
		"artist-credit": []map[string]any{{"name": artist}},
	}
}

func release(id, format string) map[string]any {
	return map[string]any{"id": id, "media": []map[string]any{{"format": format}}}
}

// The case that motivated the provider change: iTunes does not know
// "From Nowhere" and returned Mixed Signals. MusicBrainz finds it by fields.
func TestFetchReturnsTheArtOfTheMatchingReleaseGroup(t *testing.T) {
	square := jpegOfSize(t, 500, 500)
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-1", "From Nowhere", "Neon Harbor")},
		releases:      []map[string]any{release("rel-cd", "CD")},
		art:           map[string][]byte{"/release/rel-cd/front-500": square},
	}

	data, mime, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "From Nowhere")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !bytes.Equal(data, square) {
		t.Error("the edition cover bytes must be returned")
	}
	if mime != "image/jpeg" {
		t.Errorf("mime inattendu: %q", mime)
	}
}

// A release-group with a different title must never be retained, even if it is
// the only result returned - that is exactly iTunes' mistake.
func TestFetchRejectsAReleaseGroupForAnotherAlbum(t *testing.T) {
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-ht", "Mixed Signals", "Neon Harbor")},
		art:           map[string][]byte{"/release-group/rg-ht/front-500": jpegOfSize(t, 500, 500)},
	}

	_, _, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "From Nowhere")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
	if len(s.artRequests) != 0 {
		t.Errorf("no image must be requested without a match (%v)", s.artRequests)
	}
}

func TestFetchRejectsTheRightTitleFromTheWrongArtist(t *testing.T) {
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-x", "From Nowhere", "Indubious")},
	}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "From Nowhere"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for a namesake, got %v", err)
	}
}

// Cover Art Archive serves SCANS of physical editions: the "front" image of
// From Nowhere's release-group is a cassette (measured: 320x500). In a square
// grid it would be cropped, so the CD or digital edition must be preferred -
// and the out-of-proportion scan refused even as a fallback.
func TestFetchPrefersASquareReleaseOverANonSquareReleaseGroupScan(t *testing.T) {
	cassette := jpegOfSize(t, 320, 500)
	square := jpegOfSize(t, 500, 500)
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-1", "From Nowhere", "Neon Harbor")},
		releases: []map[string]any{
			release("rel-vinyl", `12" Vinyl`),
			release("rel-digital", "Digital Media"),
		},
		art: map[string][]byte{
			"/release/rel-digital/front-500": square,
			"/release-group/rg-1/front-500":  cassette,
		},
	}

	data, _, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "From Nowhere")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !bytes.Equal(data, square) {
		t.Error("the square digital edition must take precedence over the release-group scan")
	}
	for _, p := range s.artRequests {
		if strings.Contains(p, "rel-vinyl") {
			t.Errorf("the vinyl must not be queried (%v)", s.artRequests)
		}
	}
}

func TestFetchRejectsANonSquareScanEvenAsLastResort(t *testing.T) {
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-1", "From Nowhere", "Neon Harbor")},
		art: map[string][]byte{
			"/release-group/rg-1/front-500":  jpegOfSize(t, 320, 500),
			"/release-group/rg-1/front-1200": jpegOfSize(t, 383, 599),
		},
	}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "From Nowhere"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a cassette-proportioned scan must be refused, got %v", err)
	}
}

// Fallback to the release-group when no edition has an image: this is the most
// frequent case on Cover Art Archive.
func TestFetchFallsBackToTheReleaseGroupArt(t *testing.T) {
	square := jpegOfSize(t, 500, 494) // slightly imprecise scan, tolerated
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-2", "Song Of The Valley", "Skyrider")},
		releases:      []map[string]any{release("rel-cd", "CD")},
		art:           map[string][]byte{"/release-group/rg-2/front-500": square},
	}

	data, _, err := newFetcher(t, s).Fetch(context.Background(), "Skyrider", "Song Of The Valley")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !bytes.Equal(data, square) {
		t.Error("the release-group image must serve as fallback")
	}
}

// The edition suffix must not make the match fail: the user's library has
// "Song Of The Valley (Remastered 2025)".
func TestFetchToleratesEditionSuffixes(t *testing.T) {
	square := jpegOfSize(t, 500, 500)
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-3", "Song of the Valley", "Skyrider")},
		art:           map[string][]byte{"/release-group/rg-3/front-500": square},
	}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(),
		"Skyrider", "Song Of The Valley (Remastered 2025)"); err != nil {
		t.Fatalf("a legitimate match must pass: %v", err)
	}
}

// Measured against the real API: `releasegroup:"Song Of The Valley (Remastered
// 2025)"` returns NO result, while the bare title comes out with a score of
// 100. The query must therefore carry the title stripped of its edition
// suffix, the check still being done on the full title.
func TestFetchQueriesTheTitleWithoutItsEditionSuffix(t *testing.T) {
	var gotQuery string
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/release-group") {
			gotQuery = r.URL.Query().Get("query")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"release-groups": []map[string]any{}})
	}))
	defer mb.Close()

	f := musicbrainz.NewAlbumArtFetcher(nil)
	f.SetBaseURLsForTest(mb.URL, mb.URL)
	_, _, _ = f.Fetch(context.Background(), "Skyrider", "Song Of The Valley (Remastered 2025)")

	if strings.Contains(gotQuery, "Remastered") {
		t.Errorf("the edition suffix must not be queried: %q", gotQuery)
	}
	if !strings.Contains(gotQuery, "Song Of The Valley") {
		t.Errorf("the base title must be queried: %q", gotQuery)
	}
}

func TestBaseTitleStripping(t *testing.T) {
	square := jpegOfSize(t, 500, 500)
	for _, tc := range []struct{ name, libraryTitle, providerTitle string }{
		{"remaster", "Song Of The Valley (Remastered 2025)", "Song of the Valley"},
		{"deluxe", "From Nowhere (Deluxe Edition)", "From Nowhere"},
		{"brackets", "Meteora [Explicit]", "Meteora"},
		{"stacked suffixes", "Meteora (Deluxe) [Explicit]", "Meteora"},
		{"no suffix", "Mixed Signals", "Mixed Signals"},
		// A fully parenthesised title has no base to extract: it must stay
		// queryable as is.
		{"title in parentheses", "(What's the Story) Morning Glory?", "(What's the Story) Morning Glory?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &stubAPIs{
				searchResults: []map[string]any{releaseGroup("rg", tc.providerTitle, "X")},
				art:           map[string][]byte{"/release-group/rg/front-500": square},
			}
			if _, _, err := newFetcher(t, s).Fetch(context.Background(), "X", tc.libraryTitle); err != nil {
				t.Errorf("%q should have matched %q: %v", tc.libraryTitle, tc.providerTitle, err)
			}
		})
	}
}

// No result: "Orchard Essentials" is an Apple playlist, not a release.
func TestFetchReturnsNotExistWhenNothingMatches(t *testing.T) {
	s := &stubAPIs{searchResults: nil}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(), "Neon Harbor", "Orchard Essentials"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestFetchRequiresBothArtistAndAlbum(t *testing.T) {
	s := &stubAPIs{}
	f := newFetcher(t, s)
	for _, tc := range []struct{ artist, album string }{{"", "From Nowhere"}, {"Neon Harbor", ""}, {"", ""}} {
		if _, _, err := f.Fetch(context.Background(), tc.artist, tc.album); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("(%q,%q): expected os.ErrNotExist, got %v", tc.artist, tc.album, err)
		}
	}
}

// A title containing Lucene syntax must neither break the query nor make the
// search fail.
func TestFetchSanitizesLuceneSyntaxInTheQuery(t *testing.T) {
	square := jpegOfSize(t, 500, 500)
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-4", `Where Is My Mind?`, "Pixies")},
		art:           map[string][]byte{"/release-group/rg-4/front-500": square},
	}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(), "Pixies", `Where Is My Mind?`); err != nil {
		t.Fatalf("a title with '?' must be handled: %v", err)
	}
}

// The artist credit is compared strictly: a name that extends the requested
// one is a different artist.
func TestFetchRejectsAnArtistWhoseNameMerelyExtendsTheRequestedOne(t *testing.T) {
	s := &stubAPIs{
		searchResults: []map[string]any{releaseGroup("rg-x", "Purple Rain", "Prince Royce")},
		releases:      []map[string]any{release("rel-x", "CD")},
		art:           map[string][]byte{"/release/rel-x/front-500": jpegOfSize(t, 500, 500)},
	}
	if _, _, err := newFetcher(t, s).Fetch(context.Background(), "Prince", "Purple Rain"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for an artist with a longer name, got %v", err)
	}
	if len(s.artRequests) != 0 {
		t.Errorf("the other artist's cover must not be requested (%v)", s.artRequests)
	}
}
