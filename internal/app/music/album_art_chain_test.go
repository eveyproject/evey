package music_test

import (
	"context"
	"errors"
	"os"
	"testing"

	appmusic "github.com/eveyproject/evey/internal/app/music"
)

type stubSource struct {
	data  []byte
	mime  string
	err   error
	calls int
}

func (s *stubSource) Fetch(_ context.Context, _, _ string) ([]byte, string, error) {
	s.calls++
	return s.data, s.mime, s.err
}

func TestChainStopsAtTheFirstSourceThatKnowsTheAlbum(t *testing.T) {
	first := &stubSource{data: []byte("MB"), mime: "image/jpeg"}
	second := &stubSource{data: []byte("ITUNES"), mime: "image/jpeg"}

	data, mime, err := appmusic.NewChainAlbumArtFetcher(first, second).
		Fetch(context.Background(), "Neon Harbor", "From Nowhere")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(data) != "MB" || mime != "image/jpeg" {
		t.Errorf("the first source must win, got %q/%q", data, mime)
	}
	if second.calls != 0 {
		t.Errorf("the next source must not be queried (%d calls)", second.calls)
	}
}

// A source that does not know the album (os.ErrNotExist) must not stop the
// chain: that is the whole point of keeping iTunes behind MusicBrainz for
// albums missing from Cover Art Archive.
func TestChainFallsThroughOnNotExist(t *testing.T) {
	first := &stubSource{err: os.ErrNotExist}
	second := &stubSource{data: []byte("ITUNES"), mime: "image/jpeg"}

	data, _, err := appmusic.NewChainAlbumArtFetcher(first, second).
		Fetch(context.Background(), "A", "B")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(data) != "ITUNES" {
		t.Errorf("the second source must take over, got %q", data)
	}
}

// A network outage must not deprive the following sources either.
func TestChainFallsThroughOnTransientFailure(t *testing.T) {
	first := &stubSource{err: errors.New("musicbrainz status 503")}
	second := &stubSource{data: []byte("ITUNES"), mime: "image/jpeg"}

	data, _, err := appmusic.NewChainAlbumArtFetcher(first, second).
		Fetch(context.Background(), "A", "B")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(data) != "ITUNES" {
		t.Errorf("a failing source must be bypassed, got %q", data)
	}
}

// The contract matters: the caller tells "unknown album" (ErrNotExist, it then
// removes a stale image) from an outage. Exhausting the chain = absence.
func TestChainReturnsNotExistWhenNoSourceKnowsTheAlbum(t *testing.T) {
	first := &stubSource{err: os.ErrNotExist}
	second := &stubSource{err: errors.New("boom")}

	_, _, err := appmusic.NewChainAlbumArtFetcher(first, second).
		Fetch(context.Background(), "A", "B")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

// A success with an empty body must not produce a 0-byte file in the cache.
func TestChainTreatsAnEmptyBodyAsAnAbsence(t *testing.T) {
	first := &stubSource{data: nil, mime: "image/jpeg"}
	second := &stubSource{data: []byte("ITUNES"), mime: "image/jpeg"}

	data, _, err := appmusic.NewChainAlbumArtFetcher(first, second).
		Fetch(context.Background(), "A", "B")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(data) != "ITUNES" {
		t.Errorf("an empty body must be ignored, got %q", data)
	}
}

// A scan cancellation stops the chain instead of going through all the
// sources to fail as many times.
func TestChainStopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	first := &stubSource{data: []byte("MB"), mime: "image/jpeg"}
	second := &stubSource{data: []byte("ITUNES"), mime: "image/jpeg"}

	_, _, err := appmusic.NewChainAlbumArtFetcher(first, second).Fetch(ctx, "A", "B")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if first.calls != 0 || second.calls != 0 {
		t.Errorf("no source must be queried after cancellation (%d, %d)", first.calls, second.calls)
	}
}

func TestChainIgnoresNilSourcesAndHandlesAnEmptyChain(t *testing.T) {
	only := &stubSource{data: []byte("MB"), mime: "image/jpeg"}
	if _, _, err := appmusic.NewChainAlbumArtFetcher(nil, only, nil).Fetch(context.Background(), "A", "B"); err != nil {
		t.Fatalf("nil sources must be ignored: %v", err)
	}
	if _, _, err := appmusic.NewChainAlbumArtFetcher().Fetch(context.Background(), "A", "B"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty chain: expected os.ErrNotExist, got %v", err)
	}
}
