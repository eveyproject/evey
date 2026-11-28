package music

import (
	"context"
	"errors"
	"log/slog"
	"os"
)

// ChainAlbumArtFetcher queries several artwork sources in order and keeps the
// first one that recognises the album.
//
// The order carries a decision: MusicBrainz identifies the release with a
// FIELD query, so it cannot confuse two albums by the same artist; iTunes,
// with full-text search, falls back to the most popular album when the title
// is not indexed (two Neon Harbor albums showed the cover of Mixed Signals).
// MusicBrainz therefore goes first, and iTunes only covers the albums missing
// from Cover Art Archive - safe now, since it also checks the match before
// returning an image.
//
// A source's `os.ErrNotExist` means "I don't know this album": move on to the
// next one. Any other error (network, quota) is logged and we continue too, so
// an unavailable source does not deprive the following ones.
type ChainAlbumArtFetcher struct {
	fetchers []AlbumArtFetcher
}

func NewChainAlbumArtFetcher(fetchers ...AlbumArtFetcher) *ChainAlbumArtFetcher {
	kept := make([]AlbumArtFetcher, 0, len(fetchers))
	for _, f := range fetchers {
		if f != nil {
			kept = append(kept, f)
		}
	}
	return &ChainAlbumArtFetcher{fetchers: kept}
}

func (c *ChainAlbumArtFetcher) Fetch(ctx context.Context, artist, album string) ([]byte, string, error) {
	if len(c.fetchers) == 0 {
		return nil, "", os.ErrNotExist
	}
	for _, f := range c.fetchers {
		// A scan cancellation must stop the chain, not slip to the next source
		// that would fail right away.
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		data, mime, err := f.Fetch(ctx, artist, album)
		switch {
		case err == nil && len(data) > 0:
			return data, mime, nil
		case err == nil:
			// Success reported but empty body: treat as absence rather than
			// write a 0-byte file into the cache.
			continue
		case errors.Is(err, os.ErrNotExist):
			continue
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return nil, "", err
		default:
			slog.WarnContext(ctx, "album art source failed, trying the next one",
				slog.String("artist", artist), slog.String("album", album), slog.Any("err", err))
		}
	}
	// No source recognises the album: the caller must see an ABSENCE
	// (os.ErrNotExist), which it tells apart from an outage to remove any
	// stale image from the cache.
	return nil, "", os.ErrNotExist
}
