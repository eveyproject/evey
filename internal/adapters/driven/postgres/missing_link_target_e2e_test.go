package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	applib "github.com/eveyproject/evey/internal/app/library"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	mkvfakes "github.com/eveyproject/evey/internal/domain/mkv/fakes"
	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

// probedPaths records which files the scan probes.
type probedPaths struct {
	*libfakes.FakeStreamProber
	mu    sync.Mutex
	paths []string
}

func (p *probedPaths) ProbeStreams(ctx context.Context, filePath string) (*library.ProbeResult, error) {
	p.mu.Lock()
	p.paths = append(p.paths, filePath)
	p.mu.Unlock()
	return p.FakeStreamProber.ProbeStreams(ctx, filePath)
}

func (p *probedPaths) of(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, got := range p.paths {
		if got == path {
			n++
		}
	}
	return n
}

// A film reached through a link whose target does not answer (an unmounted
// disk) keeps everything: its item, a viewer's progress, its sprites and its
// detected intro, with no probe and no event, while the target is absent and
// once it is back. Removing the link itself removes the film, and the
// progress with it.
func TestMissingLinkTarget_EndToEnd_ItemProgressSpritesAndIntroStay(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	tpRepo := postgres.NewTrickplayRepository(db)
	segRepo := postgres.NewMediaSegmentRepository(db)
	wpRepo := postgres.NewWatchProgressRepository(db)
	bus := sharedfakes.NewFakeEventBus()
	scanner := libfakes.NewFakeFileScanner()
	prober := &probedPaths{FakeStreamProber: libfakes.NewFakeStreamProber()}

	const linkedPath, plainPath = "/movies/linked.mkv", "/movies/plain.mkv"
	dur, err := shared.NewDurationFromTime(90 * time.Minute)
	require.NoError(t, err)
	w, h := 1920, 1080
	for _, p := range []string{linkedPath, plainPath} {
		prober.Results[p] = &library.ProbeResult{
			Streams:   []*library.MediaStream{{StreamType: library.StreamTypeVideo, Codec: "h264", Width: &w, Height: &h, IsDefault: true}},
			Duration:  dur,
			Container: "matroska",
		}
	}
	lib := &library.Library{ID: "lib-linkgone", Name: "Movies", Type: "movie", Paths: []string{"/movies"}}
	require.NoError(t, libRepo.Create(ctx, lib))
	svc := applib.NewCommandService(libRepo, libRepo, itemRepo, postgres.NewMediaStreamRepository(db),
		postgres.NewPersonRepository(db), postgres.NewMediaPersonRepository(db),
		scanner, prober, libfakes.NewFakeSearchIndex(), bus,
		postgres.NewChapterRepository(db), mkvfakes.NewFakeContainerReader(), tpRepo, libfakes.NewFakeTrickplayGenerator(), t.TempDir(),
		postgres.NewServerConfigRepository(db))

	mod := time.Unix(1_700_000_000, 0).UTC()
	file := func(path string, size int64) library.ScannedFile {
		return library.ScannedFile{Path: path, Size: size, ModTime: mod, Fingerprint: fingerprintOf(size, mod), Title: "Film " + path, Type: library.MovieItem}
	}
	linked, plain := file(linkedPath, 4_000_000_000), file(plainPath, 3_000_000_000)
	scan := func(files ...library.ScannedFile) {
		t.Helper()
		scanner.Results["/movies"] = files
		_, _, scanErr := svc.ScanLibrary(ctx, string(lib.ID))
		require.NoError(t, scanErr)
	}

	// A row just created owes the scan one follow-up probe, one row per pass:
	// they are let through before anything is measured.
	for range 4 {
		scan(linked, plain)
	}
	item, err := itemRepo.GetByFilePath(ctx, linkedPath)
	require.NoError(t, err)
	require.NoError(t, tpRepo.Create(ctx, &library.TrickplayManifest{
		ID: "linkgone-tp", MediaItemID: item.ID, ImagePath: "/t/linkgone", AlgoVersion: 1,
		FileSize: item.File.Size, ModTime: item.File.ModTime, CreatedAt: time.Now(),
	}))
	_, err = segRepo.UpsertUnlessManual(ctx, &library.MediaSegment{
		MediaItemID: item.ID, Type: "intro", StartMs: 5_000, EndMs: 65_000, Confidence: 0.9, Source: "phash",
	})
	require.NoError(t, err)
	u := newTestUser("linkgone-u")
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	p := newTestProfile("linkgone-p", u.ID)
	require.NoError(t, postgres.NewProfileRepository(db).Create(ctx, p))
	require.NoError(t, wpRepo.Upsert(ctx, &playback.WatchProgress{
		ID: "linkgone-wp", ProfileID: p.ID, MediaItemID: item.ID, Position: mustWPDuration(t, 1_800_000),
		PlayCount: 1, LastPlayedAt: time.Now().UTC().Truncate(time.Millisecond),
	}))

	events, probes := len(bus.PublishedEvents()), prober.of(linkedPath)
	intact := func(step string) {
		t.Helper()
		got, getErr := itemRepo.GetByFilePath(ctx, linkedPath)
		require.NoError(t, getErr, "%s: the film is gone", step)
		assert.Equal(t, item.ID, got.ID, step)
		assert.Equal(t, item.File.Size, got.File.Size, step)
		assert.True(t, item.File.ModTime.Equal(got.File.ModTime), step)
		assert.Equal(t, item.File.Fingerprint, got.File.Fingerprint, step)
		wp, wpErr := wpRepo.GetByProfileAndMedia(ctx, string(p.ID), string(item.ID))
		require.NoError(t, wpErr, "%s: the progress is gone", step)
		assert.Equal(t, int64(1_800_000), wp.Position.Milliseconds(), step)
		_, tpErr := tpRepo.GetByMediaItemID(ctx, item.ID)
		require.NoError(t, tpErr, "%s: the sprites are no longer served", step)
		segs, segErr := segRepo.GetByMediaItemID(ctx, item.ID)
		require.NoError(t, segErr)
		require.Len(t, segs, 1, "%s: the detected intro is no longer served", step)
		assert.Equal(t, probes, prober.of(linkedPath), "%s: the film is probed", step)
		for _, e := range bus.PublishedEvents()[events:] {
			switch e.(type) {
			case library.LibraryScanStarted, library.LibraryScanCompleted:
			default:
				t.Errorf("%s: %T is announced", step, e)
			}
		}
	}

	scan(library.ScannedFile{Path: linkedPath, TargetMissing: true}, plain)
	intact("target absent")
	scan(linked, plain)
	intact("target back")

	// The link itself is removed.
	scanner.ExistingPaths = map[string]bool{plainPath: true}
	scan(plain)
	_, err = itemRepo.GetByFilePath(ctx, linkedPath)
	require.ErrorIs(t, err, shared.ErrNotFound, "a film whose link is removed stays in the library")
	_, err = wpRepo.GetByProfileAndMedia(ctx, string(p.ID), string(item.ID))
	require.Error(t, err, "the progress of a removed film stays")
	_, err = itemRepo.GetByFilePath(ctx, plainPath)
	require.NoError(t, err)
}
