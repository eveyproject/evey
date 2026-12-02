package itunes_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/itunes"
)

// Prod regression: the fetcher asked for limit=1 and took Results[0] WITHOUT
// checking that the returned album was the requested one. Verified live
// against the real iTunes API:
//
//	term="Neon Harbor From Nowhere"       -> "Mixed Signals (Deluxe Edition)"
//	term="Neon Harbor Orchard Essentials" -> "Mixed Signals"
//
// iTunes' full-text search falls back to the artist's most POPULAR album when
// the requested title does not match. Both Neon Harbor albums in the user's
// library therefore showed the Hybrid Theory cover. A missing cover is honest;
// a wrong cover is a lie.

type fakeITunes struct {
	results []map[string]any
	artHits int
}

func (f *fakeITunes) serve() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": f.results})
	})
	mux.HandleFunc("/art/", func(w http.ResponseWriter, _ *http.Request) {
		f.artHits++
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 'j', 'p', 'g'})
	})
	return httptest.NewServer(mux)
}

func newFetcherAgainst(t *testing.T, srv *httptest.Server) *itunes.AlbumArtFetcher {
	t.Helper()
	f := itunes.NewAlbumArtFetcher(srv.Client())
	f.SetSearchEndpointForTest(srv.URL + "/search")
	return f
}

func album(artist, collection, art string) map[string]any {
	return map[string]any{"artistName": artist, "collectionName": collection, "artworkUrl100": art}
}

func TestFetchRejectsAResultForAnotherAlbum(t *testing.T) {
	fake := &fakeITunes{results: []map[string]any{
		// What iTunes actually returns for "Neon Harbor From Nowhere".
		album("NEON HARBOR", "Mixed Signals (Deluxe Edition)", "https://x/100x100bb.jpg"),
		album("NEON HARBOR", "Meteora", "https://x/100x100bb.jpg"),
	}}
	srv := fake.serve()
	defer srv.Close()

	_, _, err := newFetcherAgainst(t, srv).Fetch(context.Background(), "Neon Harbor", "From Nowhere")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no result matches the requested album: expected os.ErrNotExist, got %v", err)
	}
	if fake.artHits != 0 {
		t.Errorf("the image must not even be downloaded when nothing matches (%d calls)", fake.artHits)
	}
}

func TestFetchPicksTheMatchingAlbumEvenWhenItIsNotFirst(t *testing.T) {
	fake := &fakeITunes{results: []map[string]any{
		album("NEON HARBOR", "Mixed Signals (Deluxe Edition)", "https://x/wrong/100x100bb.jpg"),
		album("NEON HARBOR", "From Nowhere", "https://x/right/100x100bb.jpg"),
	}}
	srv := fake.serve()
	defer srv.Close()

	// The artwork URL must be the right album's, at 600x600.
	var gotURL string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/search") {
			return srv.Client().Transport.RoundTrip(r)
		}
		gotURL = r.URL.String()
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
	})}
	f := itunes.NewAlbumArtFetcher(client)
	f.SetSearchEndpointForTest(srv.URL + "/search")

	if _, _, err := f.Fetch(context.Background(), "Neon Harbor", "From Nowhere"); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !strings.Contains(gotURL, "/right/") {
		t.Errorf("the right album's artwork must be chosen, got %q", gotURL)
	}
	if !strings.Contains(gotURL, "600x600bb") {
		t.Errorf("the artwork must be requested at 600x600, got %q", gotURL)
	}
}

// An edition title must not make a legitimate match fail: the user's library
// contains "Song Of The Valley (Remastered 2025)", and iTunes sometimes
// returns the bare title (or the reverse).
func TestFetchToleratesEditionSuffixes(t *testing.T) {
	for _, tc := range []struct{ name, asked, returned string }{
		{"suffix on the iTunes side", "Song Of The Valley", "Song Of The Valley (Remastered 2025)"},
		{"suffix on the library side", "Song Of The Valley (Remastered 2025)", "Song Of The Valley"},
		{"case and punctuation", "song of the valley!", "Song of the Valley"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeITunes{}
			srv := fake.serve()
			defer srv.Close()
			// The artwork URL must point at the test server, otherwise Fetch
			// goes out to the real network after a successful match.
			fake.results = []map[string]any{album("Skyrider", tc.returned, srv.URL+"/art/100x100bb.jpg")}
			if _, _, err := newFetcherAgainst(t, srv).Fetch(context.Background(), "Skyrider", tc.asked); err != nil {
				t.Fatalf("a legitimate match must pass: %v", err)
			}
			if fake.artHits != 1 {
				t.Errorf("the right album's artwork must be downloaded once, got %d", fake.artHits)
			}
		})
	}
}

// Same title, other artist: iTunes has many "From Nowhere" albums.
func TestFetchRejectsTheRightTitleFromTheWrongArtist(t *testing.T) {
	fake := &fakeITunes{results: []map[string]any{album("Indubious", "From Nowhere", "https://x/100x100bb.jpg")}}
	srv := fake.serve()
	defer srv.Close()

	if _, _, err := newFetcherAgainst(t, srv).Fetch(context.Background(), "Neon Harbor", "From Nowhere"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for a namesake by another artist, got %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The artist name is compared strictly: "Prince Royce" is not "Prince", even
// for an album with the same title.
func TestFetchRejectsAnArtistWhoseNameMerelyExtendsTheRequestedOne(t *testing.T) {
	fake := &fakeITunes{results: []map[string]any{
		album("Prince Royce", "Purple Rain", "https://x/100x100bb.jpg"),
	}}
	srv := fake.serve()
	defer srv.Close()

	_, _, err := newFetcherAgainst(t, srv).Fetch(context.Background(), "Prince", "Purple Rain")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for an artist with a longer name, got %v", err)
	}
	if fake.artHits != 0 {
		t.Errorf("the image must not be downloaded (%d calls)", fake.artHits)
	}
}
