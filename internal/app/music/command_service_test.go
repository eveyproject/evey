package music_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	appmusic "github.com/eveyproject/evey/internal/app/music"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/music/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// fakeFetcher is a manual fake (no mock lib) for AlbumArtFetcher.
type fakeFetcher struct {
	data  []byte
	mime  string
	err   error
	calls atomic.Int32
}

func (f *fakeFetcher) Fetch(_ context.Context, _, _ string) ([]byte, string, error) {
	f.calls.Add(1)
	return f.data, f.mime, f.err
}

func newCmdWithFakes(t *testing.T) (*appmusic.CommandService, *fakes.FakeMusicTrackRepository, *fakes.FakeMusicScanner) {
	t.Helper()
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	return cmd, repo, scanner
}

func TestCommandService_FetchMissingAlbumArt_NilFetcher(t *testing.T) {
	cmd, _, _ := newCmdWithFakes(t)
	n, err := cmd.FetchMissingAlbumArt(context.Background(), "lib1")
	if err != nil {
		t.Fatalf("expected nil err, got %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0, got %d", n)
	}
}

func TestCommandService_FetchMissingAlbumArt_EmptyDir(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	// Apply only fetcher via WithAlbumArtFetcher but dataDir="" → albumArtDir=="music_album_art" is non-empty...
	// To test the "albumArtDir == ''" branch we DON'T call WithAlbumArtFetcher.
	// Simulate by providing only fetcher via nil fetcher path already covered; so explicitly test:
	// WithAlbumArtFetcher with a non-empty dataDir sets both. The "empty dir" branch happens only when
	// fetcher is set but albumArtDir == "". Since WithAlbumArtFetcher always sets dir via filepath.Join,
	// the empty branch only trips when not configured at all → equivalent to nil fetcher case.
	// We still assert the no-op behavior for completeness.
	n, err := cmd.FetchMissingAlbumArt(context.Background(), "lib1")
	if err != nil || n != 0 {
		t.Fatalf("want (0,nil), got (%d,%v)", n, err)
	}
}

func TestCommandService_FetchMissingAlbumArt_HappyPath(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{data: []byte("IMGBYTES"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	// Seed a track with album/artist but no cover art.
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID:          "t1",
		LibraryID:   shared.LibraryID(libID),
		Title:       "T",
		Artist:      "ArtistA",
		AlbumArtist: "ArtistA",
		Album:       "AlbumX",
		FilePath:    "/m/AlbumX/t1.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 fetched, got %d", n)
	}

	// Folder-identity: cover filename is hashed from the album folder path,
	// not the (artist|album) tuple, so two folders with identical tags keep
	// separate images.
	sum := sha256.Sum256([]byte("/m/AlbumX" + "|"))
	hash := hex.EncodeToString(sum[:])
	dst := filepath.Join(cmd.AlbumArtDir(), hash+".jpg")
	got, rerr := os.ReadFile(dst)
	if rerr != nil {
		t.Fatalf("expected file written: %v", rerr)
	}
	if string(got) != "IMGBYTES" {
		t.Fatalf("bad bytes written: %q", got)
	}

	// Verify track cover url was updated with /api/v1/music/album-art/<hash>.
	tr, _ := repo.GetByID(context.Background(), "t1")
	expected := "/api/v1/music/album-art/" + hash
	if tr == nil || tr.CoverArtURL != expected {
		t.Fatalf("cover url mismatch: got %+v, want %s", tr, expected)
	}
}

// Prod regression: the external fetcher ran for ALL albums whose cached image
// was missing on disk, without checking whether the audio files already
// carried their EMBEDDED cover - and then overwrote the cover_art_url of every
// track in the folder. The MP3s of "Orchard Essentials" (Neon Harbor) embedded
// the right cover and showed Mixed Signals', guessed by iTunes. The audio file
// is authoritative: we do not guess in its place.
func TestCommandService_FetchMissingAlbumArt_SkipsAlbumsThatAlreadyHaveEmbeddedArt(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	fetcher := &fakeFetcher{data: []byte("ITUNESGUESS"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, t.TempDir())

	libID := "lib1"
	embedded := "/api/v1/music/tracks/t1/art"
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t1", LibraryID: shared.LibraryID(libID), Title: "At The Close",
		Artist: "Neon Harbor", AlbumArtist: "Neon Harbor", Album: "Orchard Essentials",
		FilePath: "/m/Essentials/01.mp3", CoverArtURL: embedded,
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 {
		t.Fatalf("no fetch expected for an album with an embedded cover, got %d", n)
	}
	if got := fetcher.calls.Load(); got != 0 {
		t.Errorf("the external source must not be queried (%d calls)", got)
	}
	tr, _ := repo.GetByID(context.Background(), "t1")
	if tr == nil || tr.CoverArtURL != embedded {
		t.Fatalf("the embedded cover must be kept intact, got %+v", tr)
	}
}

// mp3WithEmbeddedPicture forges a minimal MP3 carrying an ID3v2.3 APIC frame,
// as dhowden/tag reads it. No binary fixture in the repo: the tag structure is
// exactly what the test must exercise.
func mp3WithEmbeddedPicture(t *testing.T) []byte {
	t.Helper()
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 'f', 'a', 'k', 'e'}

	var frame []byte
	frame = append(frame, "image/jpeg"...)
	frame = append(frame, 0x00) // end of MIME
	frame = append(frame, 0x03) // picture type: front cover
	frame = append(frame, 0x00) // description vide
	frame = append(frame, jpeg...)

	body := []byte{0x00} // encodage texte : ISO-8859-1
	body = append(body, frame...)

	syncsafe := func(n int) []byte {
		return []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
	}
	be32 := func(n int) []byte {
		return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}

	var frames []byte
	frames = append(frames, "APIC"...)
	frames = append(frames, be32(len(body))...) // ID3v2.3: raw size, not syncsafe
	frames = append(frames, 0x00, 0x00)         // flags
	frames = append(frames, body...)

	out := []byte("ID3")
	out = append(out, 0x03, 0x00) // version 2.3.0
	out = append(out, 0x00)       // flags
	out = append(out, syncsafe(len(frames))...)
	out = append(out, frames...)
	return out
}

// Prod regression, REPAIR path. The old fetch had overwritten the embedded
// cover URLs of the whole folder in the database; since a scan does not
// re-upsert an unchanged file, they never came back and the album stayed
// stuck on the wrong image. The database cannot be trusted on the absence of
// a cover: a file in the folder must be reopened to decide.
func TestCommandService_FetchMissingAlbumArt_RestoresEmbeddedArtClobberedInDB(t *testing.T) {
	cmd, repo, scanner := newCmdWithFakes(t)
	fetcher := &fakeFetcher{data: []byte("ITUNESGUESS"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, t.TempDir())

	libID := "lib1"
	path := "/m/Essentials/01.mp3"
	scanner.FileData = map[string][]byte{path: mp3WithEmbeddedPicture(t)}

	// Exact prod state: the track CARRIES a cover in its file, but its
	// database row was overwritten by an album-art URL.
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t1", LibraryID: shared.LibraryID(libID), Title: "At The Close",
		Artist: "Neon Harbor", AlbumArtist: "Neon Harbor", Album: "Orchard Essentials",
		FilePath: path,
	})
	if err := repo.SetAlbumCoverArtURL(context.Background(), shared.LibraryID(libID),
		"/m/Essentials", "/api/v1/music/album-art/deadbeef"); err != nil {
		t.Fatalf("seed fetched art: %v", err)
	}

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 || fetcher.calls.Load() != 0 {
		t.Fatalf("the local cover must short-circuit the external source (n=%d, calls=%d)", n, fetcher.calls.Load())
	}
	tr, _ := repo.GetByID(context.Background(), "t1")
	if tr == nil || tr.CoverArtURL != "/api/v1/music/tracks/t1/art" {
		t.Fatalf("the embedded cover must be restored, got %+v", tr)
	}
}

// Without a cover in the file, external retrieval remains the only recourse:
// the repair above must not block the normal case.
func TestCommandService_FetchMissingAlbumArt_FallsBackToFetcherWithoutLocalArt(t *testing.T) {
	cmd, repo, scanner := newCmdWithFakes(t)
	fetcher := &fakeFetcher{data: []byte("IMGBYTES"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, t.TempDir())

	libID := "lib1"
	path := "/m/Crime/01.flac"
	scanner.FileData = map[string][]byte{path: []byte("not a tagged file")}

	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t9", LibraryID: shared.LibraryID(libID), Title: "Some Song",
		Artist: "Skyrider", AlbumArtist: "Skyrider", Album: "Song Of The Valley",
		FilePath: path,
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 1 || fetcher.calls.Load() != 1 {
		t.Fatalf("the external source must be used (n=%d, calls=%d)", n, fetcher.calls.Load())
	}
}

// Prod regression, "From Nowhere" case: no cover in the files, and an image
// fetched BEFORE the fetcher checked the match - hence the cover of another
// album. The os.Stat guard sealed that bad choice for good. An image without
// a marker must be rechecked once, and removed if the source no longer
// recognises the album.
func TestCommandService_FetchMissingAlbumArt_DropsAnUnverifiedImageTheSourceNoLongerMatches(t *testing.T) {
	cmd, repo, scanner := newCmdWithFakes(t)
	dir := t.TempDir()
	// os.ErrNotExist = "no result matches the requested album".
	fetcher := &fakeFetcher{err: os.ErrNotExist}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	path := "/m/FromZero/01.flac"
	scanner.FileData = map[string][]byte{path: []byte("flac without cover")}
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "fz1", LibraryID: shared.LibraryID(libID), Title: "Some Track",
		Artist: "Neon Harbor", AlbumArtist: "Neon Harbor", Album: "From Nowhere",
		FilePath: path,
	})

	// Image inherited from the old unverified fetch (the Mixed Signals cover),
	// WITHOUT a verification marker.
	sum := sha256.Sum256([]byte("/m/FromZero" + "|"))
	hash := hex.EncodeToString(sum[:])
	stale := filepath.Join(cmd.AlbumArtDir(), hash+".jpg")
	if err := os.MkdirAll(cmd.AlbumArtDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("WRONGCOVER"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetAlbumCoverArtURL(context.Background(), shared.LibraryID(libID),
		"/m/FromZero", "/api/v1/music/album-art/"+hash); err != nil {
		t.Fatal(err)
	}

	if _, err := cmd.FetchMissingAlbumArt(context.Background(), libID); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if fetcher.calls.Load() != 1 {
		t.Fatalf("the image without a marker must be rechecked once, got %d calls", fetcher.calls.Load())
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("the image matching no album must be removed from the cache")
	}
	tr, _ := repo.GetByID(context.Background(), "fz1")
	if tr == nil || tr.CoverArtURL != "" {
		t.Errorf("the cover must go back to empty to leave the placeholder, got %+v", tr)
	}
}

// An already verified image is never rechecked: the marker avoids querying
// the external source again on every scan.
func TestCommandService_FetchMissingAlbumArt_TrustsAnAlreadyVerifiedImage(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	fetcher := &fakeFetcher{data: []byte("IMG"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, t.TempDir())

	libID := "lib1"
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "v1", LibraryID: shared.LibraryID(libID), Title: "Some Song",
		Artist: "Skyrider", AlbumArtist: "Skyrider", Album: "Song Of The Valley",
		FilePath: "/m/Crime/01.flac",
	})

	sum := sha256.Sum256([]byte("/m/Crime" + "|"))
	hash := hex.EncodeToString(sum[:])
	if err := os.MkdirAll(cmd.AlbumArtDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(cmd.AlbumArtDir(), hash+".jpg")
	if err := os.WriteFile(img, []byte("GOODCOVER"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img+".matched", []byte("Skyrider|Song Of The Valley\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := cmd.FetchMissingAlbumArt(context.Background(), libID); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if fetcher.calls.Load() != 0 {
		t.Errorf("a marked image must not trigger a fetch (%d calls)", fetcher.calls.Load())
	}
	if b, _ := os.ReadFile(img); string(b) != "GOODCOVER" {
		t.Errorf("the verified image must stay intact, got %q", b)
	}
}

// An album where ONLY a few tracks carry an embedded cover counts as
// provided: the album cover is read from one of its tracks, so fetching
// another externally can only contradict it.
func TestCommandService_FetchMissingAlbumArt_PartialEmbeddedArtIsEnough(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	fetcher := &fakeFetcher{data: []byte("ITUNESGUESS"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, t.TempDir())

	libID := "lib1"
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "p1", LibraryID: shared.LibraryID(libID), Title: "A",
		Artist: "Band", AlbumArtist: "Band", Album: "Half Tagged",
		FilePath: "/m/Half/01.mp3", CoverArtURL: "/api/v1/music/tracks/p1/art",
	})
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "p2", LibraryID: shared.LibraryID(libID), Title: "B",
		Artist: "Band", AlbumArtist: "Band", Album: "Half Tagged",
		FilePath: "/m/Half/02.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 || fetcher.calls.Load() != 0 {
		t.Fatalf("no fetch expected (n=%d, calls=%d)", n, fetcher.calls.Load())
	}
}

// Regression: an album whose cover_art_url is already set in the DB but whose
// cached image was wiped from disk (cache cleared) must be re-fetched, not left
// broken. The old "missing art = empty URL" gate skipped it forever.
func TestCommandService_FetchMissingAlbumArt_RefetchesWhenFileWiped(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{data: []byte("FRESHBYTES"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	sum := sha256.Sum256([]byte("/m/AlbumX" + "|"))
	hash := hex.EncodeToString(sum[:])
	// Track already carries the cover URL, but the file on disk is GONE.
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID:          "t1",
		LibraryID:   shared.LibraryID(libID),
		Title:       "T",
		Artist:      "ArtistA",
		AlbumArtist: "ArtistA",
		Album:       "AlbumX",
		FilePath:    "/m/AlbumX/t1.mp3",
		CoverArtURL: "/api/v1/music/album-art/" + hash,
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 refetched, got %d", n)
	}
	got, rerr := os.ReadFile(filepath.Join(cmd.AlbumArtDir(), hash+".jpg"))
	if rerr != nil {
		t.Fatalf("expected file re-created: %v", rerr)
	}
	if string(got) != "FRESHBYTES" {
		t.Fatalf("bad bytes: %q", got)
	}
}

// An album whose cached image already exists on disk must NOT trigger a fetch.
func TestCommandService_FetchMissingAlbumArt_SkipsWhenFilePresent(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{data: []byte("SHOULD-NOT-RUN"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	sum := sha256.Sum256([]byte("/m/AlbumX" + "|"))
	hash := hex.EncodeToString(sum[:])
	// Pre-create the cached image so the gate skips the fetch. The ".matched"
	// marker is now part of "image present": an image WITHOUT a marker comes
	// from the old unverified fetcher and must be rechecked once (see
	// DropsAnUnverifiedImage...), so its absence would no longer skip the
	// fetch.
	if err := os.MkdirAll(cmd.AlbumArtDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(cmd.AlbumArtDir(), hash+".jpg")
	if err := os.WriteFile(img, []byte("EXISTING"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img+".matched", []byte("ArtistA|AlbumX\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID:          "t1",
		LibraryID:   shared.LibraryID(libID),
		Title:       "T",
		Artist:      "ArtistA",
		AlbumArtist: "ArtistA",
		Album:       "AlbumX",
		FilePath:    "/m/AlbumX/t1.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 {
		t.Fatalf("want 0 fetched (file present), got %d", n)
	}
	if fetcher.calls.Load() != 0 {
		t.Fatalf("fetcher must not be called when file present, called %d", fetcher.calls.Load())
	}
}

func TestCommandService_FetchMissingAlbumArt_NotExistErrorSkipped(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{err: os.ErrNotExist}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t1", LibraryID: shared.LibraryID(libID),
		Artist: "A", AlbumArtist: "A", Album: "B", FilePath: "/m/t.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n != 0 {
		t.Fatalf("want 0, got %d", n)
	}
	if fetcher.calls.Load() != 1 {
		t.Fatalf("expected fetcher call once, got %d", fetcher.calls.Load())
	}
	// No file written.
	entries, _ := os.ReadDir(cmd.AlbumArtDir())
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, got %d entries", len(entries))
	}
}

func TestCommandService_FetchMissingAlbumArt_OtherErrorContinues(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{err: errors.New("network boom")}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	// Two DIFFERENT folders so they count as two distinct albums under the
	// folder-identity grouping. Same folder would merge into one album.
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t1", LibraryID: shared.LibraryID(libID),
		Artist: "A1", AlbumArtist: "A1", Album: "Alb1", FilePath: "/m/Alb1/1.mp3",
	})
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t2", LibraryID: shared.LibraryID(libID),
		Artist: "A2", AlbumArtist: "A2", Album: "Alb2", FilePath: "/m/Alb2/2.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil {
		t.Fatalf("should not return err on fetch failures, got %v", err)
	}
	if n != 0 {
		t.Fatalf("want 0 fetched, got %d", n)
	}
	if fetcher.calls.Load() != 2 {
		t.Fatalf("expected 2 calls (loop continues), got %d", fetcher.calls.Load())
	}
}

func TestCommandService_FetchMissingAlbumArt_SkipsEmptyArtistOrAlbum(t *testing.T) {
	// ListAlbumsMissingArt in fake skips empty album/artist so fetcher should NOT be called.
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{data: []byte("x"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t1", LibraryID: shared.LibraryID(libID),
		Artist: "", AlbumArtist: "", Album: "", FilePath: "/m/1.mp3",
	})
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: "t2", LibraryID: shared.LibraryID(libID),
		Artist: "A", AlbumArtist: "A", Album: "", FilePath: "/m/2.mp3",
	})

	n, err := cmd.FetchMissingAlbumArt(context.Background(), libID)
	if err != nil || n != 0 {
		t.Fatalf("want (0,nil), got (%d,%v)", n, err)
	}
	if fetcher.calls.Load() != 0 {
		t.Fatalf("fetcher should not be called for empty artist/album, got %d", fetcher.calls.Load())
	}
}

func TestCommandService_FetchMissingAlbumArt_CtxCancelledMidLoop(t *testing.T) {
	cmd, repo, _ := newCmdWithFakes(t)
	dir := t.TempDir()
	fetcher := &fakeFetcher{data: []byte("x"), mime: "image/jpeg"}
	cmd.WithAlbumArtFetcher(fetcher, dir)

	libID := "lib1"
	for i := 0; i < 3; i++ {
		_, _ = repo.Upsert(context.Background(), music.Track{
			ID:        music.Track{}.ID + string(rune('a'+i)),
			LibraryID: shared.LibraryID(libID),
			Artist:    "A" + string(rune('a'+i)), AlbumArtist: "A" + string(rune('a'+i)),
			Album:    "B" + string(rune('a'+i)),
			FilePath: "/m/" + string(rune('a'+i)) + ".mp3",
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel BEFORE call → first iteration returns ctx.Err()

	n, err := cmd.FetchMissingAlbumArt(ctx, libID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v (n=%d)", err, n)
	}
}

// ---------------- parseTrack (via ScanDirectory) ----------------

// buildMinimalMP3WithID3 returns a tiny buffer with an ID3v2 header containing
// a TIT2 (title) frame. Sufficient for tag.ReadFrom to parse without audio data.
func buildMinimalMP3WithID3(title string) []byte {
	// Frame: TIT2, size = len(title)+1 (encoding byte), flags 0, encoding 0x00 (ISO-8859-1)
	frameBody := append([]byte{0x00}, []byte(title)...)
	frameHeader := []byte{'T', 'I', 'T', '2'}
	size := len(frameBody)
	frameHeader = append(frameHeader,
		byte(size>>24), byte(size>>16), byte(size>>8), byte(size),
		0x00, 0x00,
	)
	frame := append(frameHeader, frameBody...)

	// ID3v2.3 header. Tag size is syncsafe 28-bit encoding of len(frame).
	tagSize := len(frame)
	b1 := byte((tagSize >> 21) & 0x7f)
	b2 := byte((tagSize >> 14) & 0x7f)
	b3 := byte((tagSize >> 7) & 0x7f)
	b4 := byte(tagSize & 0x7f)
	header := []byte{'I', 'D', '3', 0x03, 0x00, 0x00, b1, b2, b3, b4}
	out := append(header, frame...)
	// Append MPEG sync bytes so library doesn't choke looking past the tag (not strictly needed).
	return out
}

func TestCommandService_ParseTrack_NilProber(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	libID := "lib1"
	now := time.Now()
	path := "/m/song.mp3"
	data := buildMinimalMP3WithID3("MyTitle")
	scanner.Files = []music.ScannedAudioFile{{Path: path, Size: int64(len(data)), ModTime: now, MimeType: "audio/mpeg"}}
	scanner.FileData[path] = data
	scanner.Hashes[path] = "hash-1"

	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner)
	// No prober configured.

	n, err := cmd.ScanDirectory(context.Background(), libID, "/m")
	if err != nil {
		t.Fatalf("scan err: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 track upserted, got %d", n)
	}
	got, _ := repo.ListAllByLibrary(context.Background(), shared.LibraryID(libID))
	if len(got) != 1 {
		t.Fatalf("want 1 track in repo, got %d", len(got))
	}
	tr := got[0]
	if tr.Duration != 0 || tr.Bitrate != 0 || tr.SampleRate != 0 || tr.Channels != 0 {
		t.Fatalf("prober-nil: expected zero audio fields, got %+v", tr)
	}
}

func TestCommandService_ParseTrack_ProberFillsFields(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	libID := "lib1"
	now := time.Now()
	path := "/m/song.mp3"
	data := buildMinimalMP3WithID3("MyTitle")
	scanner.Files = []music.ScannedAudioFile{{Path: path, Size: int64(len(data)), ModTime: now, MimeType: "audio/mpeg"}}
	scanner.FileData[path] = data
	scanner.Hashes[path] = "hash-1"

	prober := libfakes.NewFakeStreamProber()
	br := int64(320000)
	sr := 44100
	ch := 2
	probeDur, _ := shared.NewDurationMs(123456)
	prober.Results[path] = &library.ProbeResult{
		Duration: probeDur,
		Streams: []*library.MediaStream{
			// Video stream first to verify we skip non-audio.
			{StreamType: "video"},
			{StreamType: "audio", Bitrate: &br, SampleRate: &sr, Channels: &ch},
		},
	}

	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner).WithProber(prober)

	n, err := cmd.ScanDirectory(context.Background(), libID, "/m")
	if err != nil || n != 1 {
		t.Fatalf("scan failed: n=%d err=%v", n, err)
	}
	got, _ := repo.ListAllByLibrary(context.Background(), shared.LibraryID(libID))
	if len(got) != 1 {
		t.Fatalf("want 1, got %d", len(got))
	}
	tr := got[0]
	if tr.Duration < 123.4 || tr.Duration > 123.5 {
		t.Fatalf("duration mismatch: got %v", tr.Duration)
	}
	if tr.Bitrate != 320000 {
		t.Fatalf("bitrate: got %d", tr.Bitrate)
	}
	if tr.SampleRate != 44100 {
		t.Fatalf("samplerate: got %d", tr.SampleRate)
	}
	if tr.Channels != 2 {
		t.Fatalf("channels: got %d", tr.Channels)
	}
}

func TestCommandService_ParseTrack_ProberErrorIgnored(t *testing.T) {
	repo := fakes.NewFakeMusicTrackRepository()
	scanner := fakes.NewFakeMusicScanner()
	libID := "lib1"
	now := time.Now()
	path := "/m/song.mp3"
	data := buildMinimalMP3WithID3("MyTitle")
	scanner.Files = []music.ScannedAudioFile{{Path: path, Size: int64(len(data)), ModTime: now, MimeType: "audio/mpeg"}}
	scanner.FileData[path] = data
	scanner.Hashes[path] = "hash-1"

	prober := libfakes.NewFakeStreamProber()
	prober.Err = errors.New("probe fail")

	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), nil, scanner).WithProber(prober)

	n, err := cmd.ScanDirectory(context.Background(), libID, "/m")
	if err != nil || n != 1 {
		t.Fatalf("scan failed: n=%d err=%v", n, err)
	}
	got, _ := repo.ListAllByLibrary(context.Background(), shared.LibraryID(libID))
	if len(got) != 1 {
		t.Fatalf("want 1, got %d", len(got))
	}
	tr := got[0]
	if tr.Duration != 0 || tr.Bitrate != 0 {
		t.Fatalf("prober-err: expected zero audio fields, got dur=%v br=%d", tr.Duration, tr.Bitrate)
	}
	if tr.FilePath != path {
		t.Fatalf("filepath mismatch: %s", tr.FilePath)
	}
}

// fakeMusicSearchIndex records the tracks pushed to it, so the reconcile's
// rebuild can be asserted without a live Meilisearch.
type fakeMusicSearchIndex struct {
	indexed []music.Track
	err     error
}

func (f *fakeMusicSearchIndex) IndexTrack(_ context.Context, t music.Track) error {
	if f.err != nil {
		return f.err
	}
	f.indexed = append(f.indexed, t)
	return nil
}

func (f *fakeMusicSearchIndex) IndexTracksBatch(_ context.Context, ts []music.Track) error {
	if f.err != nil {
		return f.err
	}
	f.indexed = append(f.indexed, ts...)
	return nil
}

func (f *fakeMusicSearchIndex) RemoveTrack(_ context.Context, _ string) error { return nil }

func (f *fakeMusicSearchIndex) Search(_ context.Context, _ shared.LibraryID, _ string, _ int) ([]music.Track, error) {
	return nil, nil
}

// fakeMusicDocCounter stands in for the engine's DocumentCount so the reconcile
// decision (skip / in-sync / drift-rebuild) is unit-tested.
type fakeMusicDocCounter struct {
	count int64
	err   error
}

func (f fakeMusicDocCounter) DocumentCount(_ context.Context) (int64, error) { return f.count, f.err }

func newReconcileCmd(t *testing.T) (*appmusic.CommandService, *fakes.FakeMusicTrackRepository, *fakeMusicSearchIndex) {
	t.Helper()
	repo := fakes.NewFakeMusicTrackRepository()
	libRepo := libfakes.NewFakeLibraryRepository()
	if err := libRepo.Create(context.Background(), &library.Library{ID: shared.LibraryID("lib-m"), Type: library.Music, Name: "Music"}); err != nil {
		t.Fatalf("seed library: %v", err)
	}
	idx := &fakeMusicSearchIndex{}
	cmd := appmusic.NewCommandService(repo, sharedfakes.NewFakeEventBus(), libRepo, fakes.NewFakeMusicScanner()).WithSearchIndex(idx)
	return cmd, repo, idx
}

func seedTrack(repo *fakes.FakeMusicTrackRepository, id string) {
	_, _ = repo.Upsert(context.Background(), music.Track{
		ID: id, LibraryID: shared.LibraryID("lib-m"), Title: id, FilePath: "/m/" + id + ".mp3",
	})
}

func TestReconcileTracks_SkipsWhenEngineUnreachable(t *testing.T) {
	cmd, repo, idx := newReconcileCmd(t)
	seedTrack(repo, "t1")
	n, err := cmd.ReconcileTracks(context.Background(), idx, fakeMusicDocCounter{err: errors.New("connection refused")})
	if err != nil {
		t.Fatalf("an unreachable engine is a skip, not an error: %v", err)
	}
	if n != 0 || len(idx.indexed) != 0 {
		t.Fatalf("must not scan/index against a down engine, got n=%d indexed=%d", n, len(idx.indexed))
	}
}

func TestReconcileTracks_InSync_NoRebuild(t *testing.T) {
	cmd, repo, idx := newReconcileCmd(t)
	seedTrack(repo, "t1")
	seedTrack(repo, "t2")
	n, err := cmd.ReconcileTracks(context.Background(), idx, fakeMusicDocCounter{count: 2})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 || len(idx.indexed) != 0 {
		t.Fatalf("doc count matches db → no rebuild, got n=%d indexed=%d", n, len(idx.indexed))
	}
}

func TestReconcileTracks_DriftRebuilds(t *testing.T) {
	cmd, repo, idx := newReconcileCmd(t)
	seedTrack(repo, "t1")
	seedTrack(repo, "t2")
	seedTrack(repo, "t3")
	// Engine holds 1 doc, DB holds 3 - drift (writes dropped during an outage)
	// → full rebuild.
	n, err := cmd.ReconcileTracks(context.Background(), idx, fakeMusicDocCounter{count: 1})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 3 {
		t.Fatalf("want 3 reindexed on drift, got %d", n)
	}
	if len(idx.indexed) != 3 {
		t.Fatalf("want 3 tracks pushed to the engine, got %d", len(idx.indexed))
	}
}

// Stale docs (engine holds MORE than the DB) must NOT trigger a rebuild - a
// re-index only upserts and can't shrink the count, so it would loop every tick.
func TestReconcileTracks_StaleDocs_NoRebuild(t *testing.T) {
	cmd, repo, idx := newReconcileCmd(t)
	seedTrack(repo, "t1")
	seedTrack(repo, "t2")
	// Engine holds 5 docs, DB holds 2 → stale → skip (no loop).
	n, err := cmd.ReconcileTracks(context.Background(), idx, fakeMusicDocCounter{count: 5})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 0 || len(idx.indexed) != 0 {
		t.Fatalf("stale-doc divergence must NOT rebuild (would loop), got n=%d indexed=%d", n, len(idx.indexed))
	}
}

// clearableMusicIndex is an engine that can be wiped, like Meilisearch.
type clearableMusicIndex struct {
	fakeMusicSearchIndex
	cleared int
}

func (c *clearableMusicIndex) Clear(_ context.Context) error { c.cleared++; return nil }

// An engine that can be wiped is wiped then rebuilt when it holds MORE docs
// than the DB (ghosts of a deleted library or a dropped delete): an upsert
// alone never shrinks it, and search kept serving the ghosts.
func TestReconcileTracks_StaleDocs_WipesThenRebuildsWhenTheEngineCan(t *testing.T) {
	cmd, repo, _ := newReconcileCmd(t)
	seedTrack(repo, "t1")
	seedTrack(repo, "t2")
	idx := &clearableMusicIndex{}
	n, err := cmd.ReconcileTracks(context.Background(), idx, fakeMusicDocCounter{count: 161})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if idx.cleared != 1 {
		t.Fatalf("want the index wiped once, got %d", idx.cleared)
	}
	if n != 2 || len(idx.indexed) != 2 {
		t.Fatalf("want the 2 DB tracks reindexed after the wipe, got n=%d indexed=%d", n, len(idx.indexed))
	}
}
