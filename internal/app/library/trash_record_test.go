package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakePosters answers PosterOf from a map of item id to a poster file.
type fakePosters map[string][2]string

func (f fakePosters) PosterOf(_ context.Context, id string) (string, string) {
	return f[id][0], f[id][1]
}

// recordFix is mergeFix with the trash keeping records: a film "film" with a
// poster on disk, a second copy "copy" of it, and the target series with one
// episode "t1" whose series has a poster.
type recordFix struct {
	*mergeFix
	records   *libfakes.FakeTrashRecordRepo
	posterDir string
	film      string
	episode   string
}

func newRecordFix(t *testing.T) *recordFix {
	t.Helper()
	f := &recordFix{mergeFix: newMergeFix(t), records: libfakes.NewFakeTrashRecordRepo(), posterDir: filepath.Join(t.TempDir(), "trash-posters")}
	art := t.TempDir()
	filmPoster, seriesPoster := filepath.Join(art, "film.jpg"), filepath.Join(art, "series.png")
	require.NoError(t, os.WriteFile(filmPoster, []byte("film poster"), 0o644))
	require.NoError(t, os.WriteFile(seriesPoster, []byte("series poster"), 0o644))
	f.svc.WithTrashRecords(f.records, fakePosters{
		"film": {filmPoster, "https://images.example/film.jpg"},
		"tgt":  {seriesPoster, ""},
		"copy": {"", "https://images.example/copy.jpg"},
	}, f.posterDir)
	ctx := context.Background()
	year := 1995
	f.film = f.p("Films", "Heat (1995)", "Heat (1995) 720p.mkv")
	for id, path := range map[string]string{"film": f.film, "copy": f.p("Films", "Heat (1995)", "Heat (1995) 2160p.mkv")} {
		write(t, path, 8)
		require.NoError(t, f.items.Create(ctx, &library.MediaItem{ID: shared.MediaItemID(id), LibraryID: "lib1", Type: library.MovieItem,
			Title: "Heat", File: &library.MediaFile{Path: path, Size: 8},
			Catalog: &library.MediaCatalog{Year: &year, ProviderIDs: map[string]string{"tmdb": "949", "imdb": "tt0113277"}}}))
	}
	f.season("tgt-s2", "tgt", 2)
	f.episode = f.p(tgtShow, "S02", "Show S02E01.mkv")
	f.mergeFix.episode("t1", "tgt-s2", 1, f.episode)
	return f
}

func (f *recordFix) trashed(original string) string {
	rel, err := filepath.Rel(f.root, original)
	require.NoError(f.t, err)
	return filepath.Join(f.root, TrashDirName, rel)
}

func (f *recordFix) record(trashedPath string) *library.TrashRecord {
	f.t.Helper()
	rec, err := f.records.Get(context.Background(), trashedPath)
	require.NoError(f.t, err)
	return rec
}

var admin = TrashActor{UserID: "u-1", Name: "admin", PluginID: "librarian"}

func TestTrash_RecordsAFilmWithItsReasonKeptCopyAndPoster(t *testing.T) {
	f := newRecordFix(t)
	before := time.Now()

	out, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"film"},
		TrashBatchContext{Reason: library.TrashReasonDuplicate, Kept: map[string]string{"film": "copy"}, Actor: admin})

	require.NoError(t, err)
	require.NoError(t, out[0].Err)
	trashed := f.trashed(f.film)
	rec := f.record(trashed)
	assert.False(t, rec.TrashedAt.Before(before))
	poster := rec.PosterPath
	rec.TrashedAt, rec.PosterPath = time.Time{}, ""
	assert.Equal(t, &library.TrashRecord{
		TrashedPath: trashed, LibraryID: "lib1", OriginalPath: f.film, MediaItemID: "film", ItemType: "movie",
		Title: "Heat", Year: 1995, TmdbID: 949, ImdbID: "tt0113277",
		Reason: "duplicate", KeptPath: f.p("Films", "Heat (1995)", "Heat (1995) 2160p.mkv"),
		TrashedByID: "u-1", TrashedBy: "admin", PluginID: "librarian", PosterURL: "https://images.example/film.jpg",
	}, rec)
	assert.Equal(t, f.posterDir, filepath.Dir(poster), "a copy under the server's own folder")
	assert.Equal(t, ".jpg", filepath.Ext(poster))
	assert.Equal(t, "film poster", content(t, poster))
	assert.False(t, f.has("film"), "the item is gone, its record is what is left of it")
}

func TestTrash_RecordsAnEpisodeByItsSeries(t *testing.T) {
	f := newRecordFix(t)

	_, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"t1"}, TrashBatchContext{Reason: library.TrashReasonDuplicateEpisode, Actor: admin})

	require.NoError(t, err)
	rec := f.record(f.trashed(f.episode))
	assert.Equal(t, "episode", rec.ItemType)
	assert.Equal(t, "t1", rec.Title)
	assert.Equal(t, "Show: The Long Story", rec.SeriesTitle)
	assert.Equal(t, []int{2, 1}, []int{rec.Season, rec.Episode})
	assert.Equal(t, 2024, rec.Year, "the series' year")
	assert.Equal(t, 42, rec.TmdbID, "the series' id")
	assert.Equal(t, "duplicate_episode", rec.Reason)
	assert.Equal(t, "series poster", content(t, rec.PosterPath), "an episode is shown by its series' poster")
}

func TestTrash_RefusesAnUnknownReasonBeforeMovingAnything(t *testing.T) {
	f := newRecordFix(t)

	_, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"film"}, TrashBatchContext{Reason: "because"})

	require.ErrorIs(t, err, ErrTrashReason)
	assert.True(t, exists(f.film))
	assert.True(t, f.has("film"))
}

// The kept file is read from the server's rows: an item that does not exist,
// has no file, is the trashed one itself or lies outside its library gives
// no kept path.
func TestTrash_KeptPathComesFromTheServersRowsOnly(t *testing.T) {
	for name, keptID := range map[string]string{"unknown": "ghost", "no file": "tgt", "itself": "film", "outside": "stray", "none": ""} {
		t.Run(name, func(t *testing.T) {
			f := newRecordFix(t)
			require.NoError(t, f.items.Create(context.Background(), &library.MediaItem{ID: "stray", LibraryID: "lib1", Type: library.MovieItem,
				Title: "Stray", File: &library.MediaFile{Path: "/etc/passwd"}}))

			_, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"film"},
				TrashBatchContext{Reason: library.TrashReasonDuplicate, Kept: map[string]string{"film": keptID}})

			require.NoError(t, err)
			assert.Empty(t, f.record(f.trashed(f.film)).KeptPath)
		})
	}
}

// The move is what was asked: a record that cannot be written neither fails
// nor undoes it, and leaves no poster copy without a row.
func TestTrash_ARecordThatCannotBeWrittenDoesNotUndoTheMove(t *testing.T) {
	f := newRecordFix(t)
	f.records.ErrSave = errors.New("database is gone")

	out, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"film"}, TrashBatchContext{Reason: library.TrashReasonManual})

	require.NoError(t, err)
	require.NoError(t, out[0].Err)
	assert.True(t, exists(f.trashed(f.film)))
	assert.False(t, exists(f.film))
	assert.False(t, f.has("film"))
	left, _ := filepath.Glob(filepath.Join(f.posterDir, "*"))
	assert.Empty(t, left)

	files, err := f.svc.ListTrash(context.Background())
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Nil(t, files[0].Record, "listed all the same, without what a record would say")
}

// A file copied to a trash on another disk is recorded when its copy ends.
func TestTrash_RecordsAMoveAcrossDisksOnceItIsWhole(t *testing.T) {
	crossDevice(t)
	f := newRecordFix(t)

	out, err := f.svc.TrashMediaItemsWith(context.Background(), []string{"film"}, TrashBatchContext{Reason: library.TrashReasonManual, Actor: admin})

	require.NoError(t, err)
	require.True(t, out[0].Result.Pending)
	waitFor(t, func() bool { return finished(f.bus) != nil })
	rec := f.record(f.trashed(f.film))
	assert.Equal(t, "manual", rec.Reason)
	assert.Equal(t, "film poster", content(t, rec.PosterPath))
}

func TestListTrash_GivesEachFileItsRecordAndListsBareFilesToo(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film"}, TrashBatchContext{Reason: library.TrashReasonDuplicate, Actor: admin})
	require.NoError(t, err)
	bare := filepath.Join(f.root, TrashDirName, "Films", "Dropped by hand.mkv")
	write(t, bare, 3)
	at := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	rec := f.record(f.trashed(f.film))
	rec.TrashedAt = at
	require.NoError(t, f.records.Save(ctx, rec))

	files, err := f.svc.ListTrash(ctx)

	require.NoError(t, err)
	byPath := map[string]TrashedFile{}
	for _, file := range files {
		byPath[file.Path] = file
	}
	require.Len(t, byPath, 2)
	withRecord := byPath[f.trashed(f.film)]
	require.NotNil(t, withRecord.Record)
	assert.Equal(t, "Heat", withRecord.Record.Title)
	assert.True(t, withRecord.TrashedAt.Equal(at), "the record's date, not the disk's")
	assert.Nil(t, byPath[bare].Record)
	assert.False(t, byPath[bare].TrashedAt.IsZero(), "the disk's date for a file without a record")
}

// A record whose file was deleted by hand is not listed, and goes with its
// poster copy the next time the trash is read.
func TestListTrash_DropsARecordWhoseFileIsGone(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film", "t1"}, TrashBatchContext{})
	require.NoError(t, err)
	gone := f.trashed(f.film)
	poster := f.record(gone).PosterPath
	require.NoError(t, os.Remove(gone))

	files, err := f.svc.ListTrash(ctx)

	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, f.trashed(f.episode), files[0].Path)
	_, err = f.records.Get(ctx, gone)
	require.ErrorIs(t, err, shared.ErrNotFound)
	assert.False(t, exists(poster))
	assert.NotNil(t, files[0].Record)
}

// A trash folder that cannot be read proves nothing: its records stay.
func TestListTrash_KeepsRecordsWhenTheTrashFolderIsNotThere(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film"}, TrashBatchContext{})
	require.NoError(t, err)
	require.NoError(t, os.Rename(filepath.Join(f.root, TrashDirName), filepath.Join(f.root, "unmounted")))

	files, err := f.svc.ListTrash(ctx)

	require.NoError(t, err)
	assert.Empty(t, files)
	assert.NotNil(t, f.record(f.trashed(f.film)))
}

func TestTrash_RestoreAndPurgeForgetTheRecordAndItsPoster(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film", "t1"}, TrashBatchContext{Actor: admin})
	require.NoError(t, err)
	film, episode := f.trashed(f.film), f.trashed(f.episode)
	filmPoster, episodePoster := f.record(film).PosterPath, f.record(episode).PosterPath
	variant := filmPoster[:len(filmPoster)-len(filepath.Ext(filmPoster))] + "_w342.webp"
	require.NoError(t, os.WriteFile(variant, []byte("resized"), 0o644))

	_, _, err = f.svc.RestoreTrashedFile(ctx, film)
	require.NoError(t, err)
	_, err = f.records.Get(ctx, film)
	require.ErrorIs(t, err, shared.ErrNotFound)
	assert.False(t, exists(filmPoster))
	assert.False(t, exists(variant), "the resized copies go too")
	assert.True(t, exists(episodePoster), "another file's poster stays")

	res, err := f.svc.PurgeTrash(ctx, []string{episode}, false)
	require.NoError(t, err)
	require.Len(t, res.Purged, 1)
	_, err = f.records.Get(ctx, episode)
	require.ErrorIs(t, err, shared.ErrNotFound)
	assert.False(t, exists(episodePoster))
}

func TestTrash_RestoreBatchForgetsTheRecords(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film"}, TrashBatchContext{})
	require.NoError(t, err)

	out, err := f.svc.RestoreTrashedFiles(ctx, []string{f.trashed(f.film)})

	require.NoError(t, err)
	require.NoError(t, out[0].Err)
	_, err = f.records.Get(ctx, f.trashed(f.film))
	require.ErrorIs(t, err, shared.ErrNotFound)
}

// The poster is found from the record alone, for a path inside a library
// trash and nothing else; the trashed file itself is never needed.
func TestTrashedPoster_AnswersFromTheRecordOnly(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"film", "copy"}, TrashBatchContext{})
	require.NoError(t, err)
	film, copyPath := f.trashed(f.film), f.trashed(f.p("Films", "Heat (1995)", "Heat (1995) 2160p.mkv"))
	bare := filepath.Join(f.root, TrashDirName, "Films", "Dropped by hand.mkv")
	write(t, bare, 3)
	// Unreadable from here on: a poster lookup that opened it would fail.
	require.NoError(t, os.Chmod(film, 0))

	local, url, err := f.svc.TrashedPoster(ctx, film)
	require.NoError(t, err)
	assert.Equal(t, "film poster", content(t, local))
	assert.Equal(t, "https://images.example/film.jpg", url)

	local, url, err = f.svc.TrashedPoster(ctx, copyPath)
	require.NoError(t, err)
	assert.Empty(t, local, "no file was held for that one")
	assert.Equal(t, "https://images.example/copy.jpg", url)

	_, _, err = f.svc.TrashedPoster(ctx, bare)
	require.ErrorIs(t, err, shared.ErrNotFound, "a file without a record has no poster")
	for _, p := range []string{f.film, "/etc/passwd", filepath.Join(f.root, TrashDirName), "relative.mkv",
		filepath.Join(f.root, TrashDirName, "..", "Films", "x.mkv")} {
		_, _, err = f.svc.TrashedPoster(ctx, p)
		require.ErrorIs(t, err, ErrPurgeNotInTrash, p)
	}
}

// A record that names a poster outside the server's own copies is not
// served as a file.
func TestTrashedPoster_ServesOnlyItsOwnCopies(t *testing.T) {
	f := newRecordFix(t)
	ctx := context.Background()
	_, err := f.svc.TrashMediaItemsWith(ctx, []string{"copy"}, TrashBatchContext{})
	require.NoError(t, err)
	trashed := f.trashed(f.p("Films", "Heat (1995)", "Heat (1995) 2160p.mkv"))
	rec := f.record(trashed)
	rec.PosterPath, rec.PosterURL = "/etc/passwd", ""
	require.NoError(t, f.records.Save(ctx, rec))

	_, _, err = f.svc.TrashedPoster(ctx, trashed)

	require.ErrorIs(t, err, shared.ErrNotFound)
}
