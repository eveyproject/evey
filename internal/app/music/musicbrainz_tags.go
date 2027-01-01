package music

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/dhowden/tag"
	"github.com/dhowden/tag/mbz"

	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/mbid"
)

// musicBrainzIDs returns the MusicBrainz release group and release a file is
// tagged with (Picard, beets...), "" for one that is missing or malformed.
// Each is read from its own tag: a MusicBrainz id does not say which kind of
// entity it names, so an id is never taken for another kind.
func musicBrainzIDs(m tag.Metadata) (releaseGroup, release string) {
	info := mbz.Extract(m)
	return mbid.Normalize(info.Get(mbz.ReleaseGroup)), mbid.Normalize(info.Get(mbz.Album))
}

// trackAndDiscTotals returns how many tracks the file's disc has and how many
// discs its album has, 0 when the tags do not say. Vorbis comments name them
// TRACKTOTAL / DISCTOTAL or, as some taggers write them, TOTALTRACKS /
// TOTALDISCS.
func trackAndDiscTotals(m tag.Metadata) (tracks, discs int) {
	_, tracks = m.Track()
	_, discs = m.Disc()
	raw := m.Raw()
	if tracks == 0 {
		tracks = rawInt(raw, "totaltracks")
	}
	if discs == 0 {
		discs = rawInt(raw, "totaldiscs")
	}
	return tracks, discs
}

func rawInt(raw map[string]any, key string) int {
	s, _ := raw[key].(string)
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// musicBrainzReadPage bounds one page of the tracks whose tags are read again.
const musicBrainzReadPage = 500

// readMusicBrainzTags reads, tags only, the files of the library scanned before
// their MusicBrainz ids were stored: a scan skips an unchanged file, so without
// this pass an album already in the library would never answer a request. Each
// file is read once; one the scan cannot open stays unread for the next scan.
// One file at a time, after the scan's own work: it is a one-off catch-up.
func (s *CommandService) readMusicBrainzTags(ctx context.Context, libraryID string) {
	after, read := "", 0
	for ctx.Err() == nil {
		page, err := s.tracks.ListMusicBrainzUnread(ctx, shared.LibraryID(libraryID), after, musicBrainzReadPage)
		if err != nil {
			slog.WarnContext(ctx, "music: list tracks without MusicBrainz tags", slog.Any("err", err))
			break
		}
		if len(page) == 0 {
			break
		}
		for _, t := range page {
			after = t.ID
			if ctx.Err() != nil {
				break
			}
			ids, ok := s.releaseTags(ctx, t.FilePath)
			if !ok {
				continue
			}
			if err := s.tracks.SetMusicBrainzTags(ctx, t.ID, ids); err != nil {
				slog.WarnContext(ctx, "music: store MusicBrainz tags", slog.String("track_id", t.ID), slog.Any("err", err))
				continue
			}
			read++
		}
	}
	if read > 0 {
		slog.InfoContext(ctx, "music: MusicBrainz tags read for tracks scanned before",
			slog.String("library_id", libraryID), slog.Int("tracks", read))
	}
}

// releaseTags reads what a file's tags say of MusicBrainz. ok is false when the
// file cannot be opened or its tags not parsed in time; a file whose tags do not
// parse at all is read, with nothing to store.
func (s *CommandService) releaseTags(ctx context.Context, path string) (music.Track, bool) {
	f, err := s.scanner.OpenFile(path)
	if err != nil {
		return music.Track{}, false
	}
	type result struct {
		t  music.Track
		ok bool
	}
	ch := make(chan result, 1)
	go func() {
		defer f.Close()
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "music: MusicBrainz tag read panic", slog.Any("recover", r), slog.String("file", path))
				ch <- result{ok: true}
			}
		}()
		m, err := tag.ReadFrom(f)
		if err != nil {
			ch <- result{ok: true}
			return
		}
		var t music.Track
		t.MBReleaseGroupID, t.MBReleaseID = musicBrainzIDs(m)
		t.TrackTotal, t.DiscTotal = trackAndDiscTotals(m)
		ch <- result{t, true}
	}()
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case r := <-ch:
		return r.t, r.ok
	case <-tctx.Done():
		slog.WarnContext(ctx, "music: MusicBrainz tag read timeout", slog.String("file", path))
		return music.Track{}, false
	}
}
