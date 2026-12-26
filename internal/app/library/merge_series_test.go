package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/filesystem"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	mkvfakes "github.com/eveyproject/evey/internal/domain/mkv/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mergeFix is a television library on disk, read by the real scanner, with
// two entries of one show: "Show" (the target, id tgt) and "Show the long
// story" (the source, id src), both matched to the same TMDB id.
type mergeFix struct {
	t       *testing.T
	svc     *CommandService
	items   *libfakes.FakeMediaItemCommandRepo
	bus     *sharedfakes.FakeEventBus
	search  *libfakes.FakeSearchIndex
	root    string
	changed []shared.MediaItemID
}

const (
	srcShow = "Show the long story"
	tgtShow = "Show"
)

func newMergeFix(t *testing.T, roots ...string) *mergeFix {
	t.Helper()
	if len(roots) == 0 {
		roots = []string{t.TempDir()}
	}
	libQuery := libfakes.NewFakeLibraryQueryRepo()
	libQuery.Seed(&library.Library{ID: "lib1", Name: "Series", Type: "tvshow", Paths: roots})
	libQuery.Seed(&library.Library{ID: "lib2", Name: "Other", Type: "tvshow", Paths: []string{t.TempDir()}})
	f := &mergeFix{t: t, items: libfakes.NewFakeMediaItemCommandRepo(), bus: sharedfakes.NewFakeEventBus(),
		search: libfakes.NewFakeSearchIndex(), root: roots[0]}
	f.svc = NewCommandService(libfakes.NewFakeLibraryCommandRepo(), libQuery, f.items, libfakes.NewFakeMediaStreamRepository(),
		libfakes.NewFakePersonRepository(), libfakes.NewFakeMediaPersonRepository(), filesystem.NewScanner(),
		libfakes.NewFakeStreamProber(), f.search, f.bus, libfakes.NewFakeChapterRepository(),
		mkvfakes.NewFakeContainerReader(), libfakes.NewFakeTrickplayRepository(), libfakes.NewFakeTrickplayGenerator(), "/cache", nil)
	f.svc.WithItemInvalidator(func(id shared.MediaItemID) { f.changed = append(f.changed, id) })
	f.series("src", srcShow, "42")
	f.series("tgt", tgtShow, "42")
	return f
}

func (f *mergeFix) series(id, scanTitle, tmdb string) {
	f.t.Helper()
	year := 2024
	it := &library.MediaItem{ID: shared.MediaItemID(id), LibraryID: "lib1", Type: library.Series, Title: "Show: The Long Story",
		ScanTitle: scanTitle, File: &library.MediaFile{Fingerprint: "series:lib1:" + normShowKey(scanTitle)},
		Catalog: &library.MediaCatalog{Year: &year}}
	if tmdb != "" {
		it.Catalog.ProviderIDs = map[string]string{"tmdb": tmdb}
	}
	require.NoError(f.t, f.items.Create(context.Background(), it))
}

func (f *mergeFix) season(id, seriesID string, n int) {
	f.t.Helper()
	parent := f.get(seriesID)
	require.NoError(f.t, f.items.Create(context.Background(), &library.MediaItem{ID: shared.MediaItemID(id), LibraryID: "lib1",
		Type: library.Season, ParentID: seriesID, Title: fmt.Sprintf("Saison %d", n), ScanTitle: fmt.Sprintf("Season %d", n),
		IndexNumber: &n, File: &library.MediaFile{Fingerprint: fmt.Sprintf("season:lib1:%s:%d", normShowKey(parent.ScanTitle), n)}}))
}

// episode writes the file (content is its id) and its row, as a scan left it.
func (f *mergeFix) episode(id, parentID string, n int, path string) {
	f.t.Helper()
	write(f.t, path, 0)
	require.NoError(f.t, os.WriteFile(path, []byte(id), 0o640))
	f.row(id, parentID, n, path)
}

func (f *mergeFix) row(id, parentID string, n int, path string) {
	f.t.Helper()
	it := &library.MediaItem{ID: shared.MediaItemID(id), LibraryID: "lib1", Type: library.Episode, ParentID: parentID,
		Title: id, ScanTitle: id, IndexNumber: &n, File: &library.MediaFile{Path: path, ParserVersion: library.ParserVersion}}
	if info, err := os.Stat(path); err == nil {
		it.File.Size, it.File.ModTime = info.Size(), info.ModTime()
		it.File.Fingerprint = fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
	}
	require.NoError(f.t, f.items.Create(context.Background(), it))
}

func (f *mergeFix) get(id string) *library.MediaItem {
	f.t.Helper()
	it, err := f.items.GetByID(context.Background(), shared.MediaItemID(id))
	require.NoError(f.t, err)
	return it
}

func (f *mergeFix) has(id string) bool {
	_, err := f.items.GetByID(context.Background(), shared.MediaItemID(id))
	return err == nil
}

func (f *mergeFix) p(parts ...string) string {
	return filepath.Join(append([]string{f.root}, parts...)...)
}

func (f *mergeFix) merge() MergeResult {
	f.t.Helper()
	res, err := f.svc.MergeSeries(context.Background(), "src", "tgt")
	require.NoError(f.t, err)
	return res
}

func (f *mergeFix) preview() MergePlan {
	f.t.Helper()
	plan, err := f.svc.PreviewMergeSeries(context.Background(), "src", "tgt")
	require.NoError(f.t, err)
	return plan
}

func content(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	return string(b)
}

func lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// twoEntries seeds the usual case: the target holds S02E01, the source S02E03
// with a subtitle and an .nfo, each in its own folder.
func twoEntries(t *testing.T) *mergeFix {
	t.Helper()
	f := newMergeFix(t)
	f.season("tgt-s2", "tgt", 2)
	f.episode("t1", "tgt-s2", 1, f.p(tgtShow, "S02", "Show S02E01 - 1080P.mkv"))
	f.season("src-s2", "src", 2)
	f.episode("e3", "src-s2", 3, f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv"))
	touch(t, f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.fr.srt"))
	touch(t, f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.nfo"))
	return f
}

// The scan files an episode by the show title its FILE NAME states, whatever
// folder holds it: a file only moved into the other entry's folder, even
// with its row refiled by hand, is split off again at the next scan. This is
// why a merge renames what it moves.
func TestScan_FilesAnEpisodeByTheTitleInItsName_NotByItsFolder(t *testing.T) {
	f := twoEntries(t)
	from := f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")
	to := f.p(tgtShow, "S02", "Show the long story S02E03 - 1080P.mkv")
	require.NoError(t, os.Rename(from, to))
	e3 := f.get("e3")
	e3.File.Path, e3.ParentID = to, "tgt-s2"
	require.NoError(t, f.items.Update(context.Background(), e3))

	_, _, err := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err)

	assert.Equal(t, "src-s2", f.get("e3").ParentID, "the scan put the episode back under the entry its name states")
}

func TestMergeSeries_MovesFilesAndCompanionsAndRefilesTheEpisode(t *testing.T) {
	f := twoEntries(t)
	from := f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")
	to := f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")

	res := f.merge()

	require.Empty(t, res.Failed)
	require.Empty(t, res.Skipped)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, MergeMove{EpisodeID: "e3", Season: 2, Episode: 3, From: from, To: to, Size: 2, Companions: 2, State: MergeMoveOK}, res.Moved[0])
	assert.True(t, res.SourceRemoved)
	assert.Equal(t, "e3", content(t, to))
	assert.True(t, exists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.fr.srt")), "the subtitle follows under the new name")
	assert.True(t, exists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.nfo")))
	assert.False(t, lexists(f.p(srcShow)), "the folders the merge emptied are gone")
	assert.True(t, exists(f.root), "never the library's own folder")

	e3 := f.get("e3")
	assert.Equal(t, to, e3.File.Path)
	assert.Equal(t, "tgt-s2", e3.ParentID)
	assert.NotEmpty(t, e3.File.Fingerprint, "the same row: its history and streams are keyed by its id")
	assert.False(t, f.has("src"))
	assert.False(t, f.has("src-s2"))
	var removed []string
	for _, e := range f.bus.PublishedEvents() {
		if r, ok := e.(library.MediaItemRemoved); ok {
			removed = append(removed, string(r.MediaItemID))
		}
	}
	assert.ElementsMatch(t, []string{"src-s2", "src"}, removed, "removed the way an admin delete is")
	assert.Contains(t, f.changed, shared.MediaItemID("e3"), "the read cache drops the moved episode")

	// What a scan then reads is what the merge left: no second entry again.
	_, _, err := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err)
	assert.Equal(t, "tgt-s2", f.get("e3").ParentID)
	series := 0
	for _, it := range f.items.All() {
		if it.Type == library.Series && it.LibraryID == "lib1" {
			series++
		}
	}
	assert.Equal(t, 1, series, "the next scan does not split the series again")
}

func TestMergeSeries_PreviewSaysExactlyWhatTheMergeDoes(t *testing.T) {
	f := twoEntries(t)
	f.episode("e1", "src-s2", 1, f.p(srcShow, "S02", "Show the long story S02E01.mkv")) // the target has S02E01
	f.episode("e4", "src-s2", 4, f.p(srcShow, "S02", "Show the long story S02E04.mkv"))
	touch(t, f.p(tgtShow, "S02", "Show S02E04.mkv")) // a file nobody indexed is in the way

	plan := f.preview()
	require.Equal(t, MergeOK, plan.State)
	assert.Equal(t, MergeSide{ID: "src", Title: "Show: The Long Story", Year: 2024, Folder: f.p(srcShow), Episodes: 3}, plan.Source)
	assert.Equal(t, MergeSide{ID: "tgt", Title: "Show: The Long Story", Year: 2024, Folder: f.p(tgtShow), Episodes: 1}, plan.Target)
	states := map[string]MergeMoveState{}
	for _, m := range plan.Moves {
		states[m.EpisodeID] = m.State
	}
	assert.Equal(t, map[string]MergeMoveState{"e1": MergeMoveConflictEpisode, "e3": MergeMoveOK, "e4": MergeMoveConflictPath}, states)

	res := f.merge()

	var ok, kept []MergeMove
	for _, m := range plan.Moves {
		if m.State == MergeMoveOK {
			ok = append(ok, m)
		} else {
			kept = append(kept, m)
		}
	}
	assert.Equal(t, ok, res.Moved)
	assert.Equal(t, kept, res.Skipped)
	assert.Empty(t, res.Failed)
	assert.False(t, res.SourceRemoved, "the source still holds the episodes that stayed")
	assert.True(t, exists(f.p(srcShow, "S02", "Show the long story S02E01.mkv")), "an episode the target has stays where it is")
	assert.Equal(t, "e4", content(t, f.p(srcShow, "S02", "Show the long story S02E04.mkv")))
	assert.Equal(t, "x", content(t, f.p(tgtShow, "S02", "Show S02E04.mkv")), "a file in the way is never replaced")
	assert.Equal(t, "src-s2", f.get("e1").ParentID)
	assert.Equal(t, "src-s2", f.get("e4").ParentID)
	assert.True(t, f.has("src-s2"))
}

func TestMergeSeries_ASubtitleInTheWayKeepsTheEpisodeInPlace(t *testing.T) {
	f := twoEntries(t)
	touch(t, f.p(tgtShow, "S02", "Show S02E03 - 1080P.fr.srt"))

	plan := f.preview()
	require.Len(t, plan.Moves, 1)
	assert.Equal(t, MergeMoveConflictPath, plan.Moves[0].State)
	res := f.merge()
	assert.Empty(t, res.Moved)
	assert.True(t, exists(f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")))
	assert.False(t, exists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")))
}

// A second merge finds nothing to do: the source is gone.
func TestMergeSeries_IsIdempotent(t *testing.T) {
	f := twoEntries(t)
	f.merge()
	updates := len(f.items.UpdatedIDs)

	_, err := f.svc.MergeSeries(context.Background(), "src", "tgt")

	var refused *MergeRefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, MergeNotFound, refused.State)
	assert.Len(t, f.items.UpdatedIDs, updates)
	assert.Equal(t, "e3", content(t, f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")))
}

// With the source kept alive by an episode that stays, a second merge moves
// nothing more.
func TestMergeSeries_SecondRunMovesNothingMore(t *testing.T) {
	f := twoEntries(t)
	f.episode("e1", "src-s2", 1, f.p(srcShow, "S02", "Show the long story S02E01.mkv"))
	require.Len(t, f.merge().Moved, 1)

	res := f.merge()

	assert.Empty(t, res.Moved)
	require.Len(t, res.Skipped, 1)
	assert.Equal(t, MergeMoveConflictEpisode, res.Skipped[0].State)
}

// A season the target lacks joins it whole: the same row, with its title.
func TestMergeSeries_ASeasonTheTargetLacksJoinsItWhole(t *testing.T) {
	f := twoEntries(t)
	f.season("src-s3", "src", 3)
	f.episode("e31", "src-s3", 1, f.p(srcShow, "S03", "Show the long story S03E01.mkv"))
	f.episode("e32", "src-s3", 2, f.p(srcShow, "S03", "Show the long story S03E02.mkv"))

	res := f.merge()

	require.Len(t, res.Moved, 3)
	s3 := f.get("src-s3")
	assert.Equal(t, "tgt", s3.ParentID)
	assert.Equal(t, "Saison 3", s3.Title, "what enrichment gave the season stays")
	assert.Equal(t, "season:lib1:show:3", s3.File.Fingerprint, "the key a scan looks the target's season up by")
	assert.Equal(t, "src-s3", f.get("e31").ParentID)
	assert.Equal(t, f.p(tgtShow, "S03", "Show S03E02.mkv"), f.get("e32").File.Path)
	assert.True(t, res.SourceRemoved)

	_, _, err := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err)
	assert.Equal(t, "src-s3", f.get("e31").ParentID, "the scan finds the season where the merge put it")
}

// A season the target lacks, with an episode that cannot move: the target
// gets a season of its own and the source keeps its row for what stays.
func TestMergeSeries_ASeasonHalfMovedIsMadeInTheTarget(t *testing.T) {
	f := twoEntries(t)
	f.season("src-s3", "src", 3)
	f.episode("e31", "src-s3", 1, f.p(srcShow, "S03", "Show the long story S03E01.mkv"))
	f.episode("e32", "src-s3", 2, f.p(srcShow, "S03", "Show the long story S03E02.mkv"))
	touch(t, f.p(tgtShow, "S03", "Show S03E02.mkv"))

	res := f.merge()

	require.Len(t, res.Moved, 2)
	require.Len(t, res.Skipped, 1)
	assert.Equal(t, "src", f.get("src-s3").ParentID)
	assert.Equal(t, "src-s3", f.get("e32").ParentID)
	made := f.get(f.get("e31").ParentID)
	assert.NotEqual(t, "src-s3", string(made.ID))
	assert.Equal(t, "tgt", made.ParentID)
	assert.Equal(t, library.Season, made.Type)
	assert.Equal(t, 3, *made.IndexNumber)
	assert.Equal(t, "Season 3", made.ScanTitle)
	assert.False(t, res.SourceRemoved)
	assert.False(t, f.has("src-s2"), "the season that emptied is gone")
	assert.True(t, exists(f.p(srcShow, "S03")), "a folder that still holds a file stays")
	assert.False(t, lexists(f.p(srcShow, "S02")))
}

// An episode that hangs under its series, with no season, hangs under the
// target the same way.
func TestMergeSeries_AnEpisodeUnderTheSeriesItself(t *testing.T) {
	f := twoEntries(t)
	f.episode("flat", "src", 7, f.p(srcShow, "Show the long story S01E07.mkv"))

	res := f.merge()

	require.Len(t, res.Moved, 2)
	assert.Equal(t, "tgt", f.get("flat").ParentID)
	assert.Equal(t, f.p(tgtShow, "Show S01E07.mkv"), f.get("flat").File.Path, "no season folder at the source, none at the target")
}

func TestMergeSeries_RefusesWhatIsNotTwoEntriesOfOneSeries(t *testing.T) {
	f := twoEntries(t)
	ctx := context.Background()
	require.NoError(t, f.items.Create(ctx, &library.MediaItem{ID: "film", LibraryID: "lib1", Type: library.MovieItem, Title: "Film"}))
	require.NoError(t, f.items.Create(ctx, &library.MediaItem{ID: "far", LibraryID: "lib2", Type: library.Series, Title: "Show: The Long Story",
		Catalog: &library.MediaCatalog{ProviderIDs: map[string]string{"tmdb": "42"}}}))
	f.series("other", "Other show", "77")
	f.series("bare", "Bare", "42") // same work, no file: nowhere to move to
	for _, c := range []struct {
		source, target string
		want           MergeState
	}{
		{"ghost", "tgt", MergeNotFound},
		{"src", "ghost", MergeNotFound},
		{"film", "tgt", MergeNotSeries},
		{"src", "film", MergeNotSeries},
		{"src", "src", MergeSameEntry},
		{"far", "tgt", MergeDifferentLibrary},
		{"other", "tgt", MergeDifferentSeries},
		{"src", "bare", MergeNoFolder},
	} {
		plan, err := f.svc.PreviewMergeSeries(ctx, c.source, c.target)
		require.NoError(t, err)
		assert.Equal(t, c.want, plan.State, "%s into %s", c.source, c.target)
		assert.Empty(t, plan.Moves)

		_, err = f.svc.MergeSeries(ctx, c.source, c.target)
		var refused *MergeRefusedError
		require.ErrorAs(t, err, &refused, "%s into %s", c.source, c.target)
		assert.Equal(t, c.want, refused.State)
	}
	assert.True(t, exists(f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")), "a refusal moves nothing")
	assert.Empty(t, f.items.UpdatedIDs)
}

func TestSameWork_ProviderIDsThenTitleAndYear(t *testing.T) {
	mk := func(title string, year int, ids map[string]string) *library.MediaItem {
		it := &library.MediaItem{Title: title, Catalog: &library.MediaCatalog{ProviderIDs: ids}}
		if year != 0 {
			it.Catalog.Year = &year
		}
		return it
	}
	assert.True(t, sameWork(mk("A", 2020, map[string]string{"tmdb": "1"}), mk("B", 2021, map[string]string{"tmdb": "1"})))
	assert.False(t, sameWork(mk("A", 2020, map[string]string{"tmdb": "1"}), mk("A", 2020, map[string]string{"tmdb": "2"})))
	assert.False(t, sameWork(mk("A", 2020, map[string]string{"tmdb": "1", "imdb": "tt1"}), mk("A", 2020, map[string]string{"tmdb": "2", "imdb": "tt1"})),
		"TMDB decides when both have it")
	assert.True(t, sameWork(mk("A", 2020, map[string]string{"imdb": "tt1"}), mk("B", 2021, map[string]string{"tmdb": "9", "imdb": "tt1"})))
	assert.True(t, sameWork(mk("Les  Revenants", 2012, nil), mk("les revenants", 2012, map[string]string{"tmdb": "9"})))
	assert.True(t, sameWork(mk("Pokémon", 1997, nil), mk("POKEMON", 1997, nil)), "case and accents aside")
	assert.False(t, sameWork(mk("Sherlock Holmes", 1954, nil), mk("Sherlock Holmes", 1984, nil)), "a remake is another series")
	assert.False(t, sameWork(&library.MediaItem{Title: "A"}, &library.MediaItem{Title: "B"}))
}

// escapes lists, for one fixture, what a link could bring out of the library.
func assertNothingLeftTheLibrary(t *testing.T, f *mergeFix, outsideDir string, before []string) {
	t.Helper()
	entries, err := os.ReadDir(outsideDir)
	require.NoError(t, err)
	var now []string
	for _, e := range entries {
		now = append(now, e.Name())
	}
	assert.ElementsMatch(t, before, now, "the folder outside the library is as it was")
	assert.Empty(t, f.items.UpdatedIDs, "no entry was rewritten")
}

// A link in place of a folder of the source: the file the library shows
// lives elsewhere, and is left there.
func TestMergeSeries_RefusesASourceReachedThroughALink(t *testing.T) {
	for _, linked := range []string{"season", "series"} {
		t.Run(linked, func(t *testing.T) {
			f := newMergeFix(t)
			f.season("tgt-s2", "tgt", 2)
			f.episode("t1", "tgt-s2", 1, f.p(tgtShow, "S02", "Show S02E01.mkv"))
			f.season("src-s2", "src", 2)
			elsewhere := t.TempDir()
			real := filepath.Join(elsewhere, "S02", "Show the long story S02E03.mkv")
			write(t, real, 9)
			if linked == "season" {
				require.NoError(t, os.MkdirAll(f.p(srcShow), 0o755))
				require.NoError(t, os.Symlink(filepath.Join(elsewhere, "S02"), f.p(srcShow, "S02")))
			} else {
				require.NoError(t, os.Symlink(elsewhere, f.p(srcShow)))
			}
			f.row("e3", "src-s2", 3, f.p(srcShow, "S02", "Show the long story S02E03.mkv"))

			plan := f.preview()
			require.Len(t, plan.Moves, 1)
			assert.Equal(t, MergeMoveOutsideLibrary, plan.Moves[0].State)
			res := f.merge()

			assert.Empty(t, res.Moved)
			assert.True(t, exists(real), "the file outside the library did not move")
			assert.False(t, exists(f.p(tgtShow, "S02", "Show S02E03.mkv")))
			assert.Empty(t, f.items.UpdatedIDs)
		})
	}
}

// A link in place of a folder of the target: the move would write outside
// the library.
func TestMergeSeries_RefusesATargetReachedThroughALink(t *testing.T) {
	for _, linked := range []string{"season", "series"} {
		t.Run(linked, func(t *testing.T) {
			f := newMergeFix(t)
			elsewhere := t.TempDir()
			f.season("tgt-s1", "tgt", 1)
			f.season("tgt-s2", "tgt", 2)
			if linked == "season" {
				f.episode("t1", "tgt-s1", 1, f.p(tgtShow, "S01", "Show S01E01.mkv"))
				require.NoError(t, os.Symlink(elsewhere, f.p(tgtShow, "S02")))
			} else {
				write(t, filepath.Join(elsewhere, "S01", "Show S01E01.mkv"), 3)
				require.NoError(t, os.Symlink(elsewhere, f.p(tgtShow)))
				f.row("t1", "tgt-s1", 1, f.p(tgtShow, "S01", "Show S01E01.mkv"))
			}
			f.season("src-s2", "src", 2)
			from := f.p(srcShow, "S02", "Show the long story S02E03.mkv")
			f.episode("e3", "src-s2", 3, from)
			var before []string
			entries, err := os.ReadDir(elsewhere)
			require.NoError(t, err)
			for _, e := range entries {
				before = append(before, e.Name())
			}

			plan := f.preview()
			require.Equal(t, MergeOK, plan.State)
			require.Len(t, plan.Moves, 1)
			assert.Equal(t, MergeMoveOutsideLibrary, plan.Moves[0].State)
			res := f.merge()

			assert.Empty(t, res.Moved)
			assert.True(t, exists(from), "the episode stays in the library")
			assertNothingLeftTheLibrary(t, f, elsewhere, before)
		})
	}
}

// The episode file itself is a link: what it points at is not the library's.
func TestMergeSeries_RefusesAFileThatIsALink(t *testing.T) {
	f := twoEntries(t)
	secret := filepath.Join(t.TempDir(), "secret.mkv")
	write(t, secret, 5)
	link := f.p(srcShow, "S02", "Show the long story S02E05.mkv")
	require.NoError(t, os.Symlink(secret, link))
	f.row("e5", "src-s2", 5, link)

	res := f.merge()

	var states []MergeMoveState
	for _, m := range res.Skipped {
		states = append(states, m.State)
	}
	assert.Equal(t, []MergeMoveState{MergeMoveOutsideLibrary}, states)
	assert.True(t, lexists(link))
	assert.True(t, exists(secret))
	assert.False(t, lexists(f.p(tgtShow, "S02", "Show S02E05.mkv")))
}

// The rooted move is the second lock: even handed a path whose folder turned
// into a link after the plan, it cannot follow it out of the library.
func TestMoveRooted_NeverFollowsALinkOutOfTheRoot(t *testing.T) {
	lib, elsewhere := t.TempDir(), t.TempDir()
	write(t, filepath.Join(lib, "Src", "a.mkv"), 4)
	write(t, filepath.Join(elsewhere, "b.mkv"), 4)
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(lib, "Out")))
	root, err := os.OpenRoot(lib)
	require.NoError(t, err)
	defer root.Close()
	ctx := context.Background()

	require.Error(t, moveRooted(ctx, root, "Src/a.mkv", root, "Out/a.mkv"), "writing through a link that leaves the root")
	require.Error(t, moveRooted(ctx, root, "Out/b.mkv", root, "Src/b.mkv"), "reading through a link that leaves the root")
	require.Error(t, moveRooted(ctx, root, "Src/a.mkv", root, "../a.mkv"))

	assert.True(t, exists(filepath.Join(lib, "Src", "a.mkv")))
	assert.True(t, exists(filepath.Join(elsewhere, "b.mkv")))
	assert.False(t, exists(filepath.Join(elsewhere, "a.mkv")))
	assert.False(t, exists(filepath.Join(lib, "Src", "b.mkv")))
}

func TestMoveRooted_NeverReplacesAFile(t *testing.T) {
	lib := t.TempDir()
	write(t, filepath.Join(lib, "a.mkv"), 4)
	write(t, filepath.Join(lib, "b.mkv"), 9)
	root, err := os.OpenRoot(lib)
	require.NoError(t, err)
	defer root.Close()

	require.ErrorIs(t, moveRooted(context.Background(), root, "a.mkv", root, "b.mkv"), ErrMergeTaken)

	info, err := os.Stat(filepath.Join(lib, "b.mkv"))
	require.NoError(t, err)
	assert.Equal(t, int64(9), info.Size())
	assert.True(t, exists(filepath.Join(lib, "a.mkv")))
}

// A stored path that climbs out of the library, or that is not the plain
// path of a file below it, is never moved.
func TestMergeSeries_RefusesStoredPathsThatLeaveTheLibrary(t *testing.T) {
	f := twoEntries(t)
	stray := filepath.Join(t.TempDir(), "Show the long story S02E05.mkv")
	write(t, stray, 5)
	f.row("out", "src-s2", 5, stray)
	f.row("climb", "src-s2", 6, f.root+"/"+srcShow+"/S02/../../../"+filepath.Base(filepath.Dir(stray))+"/Show the long story S02E05.mkv")
	f.row("dots", "src-s2", 7, f.root+"/"+srcShow+"/S02/../S02/Show the long story S02E03 - 1080P.mkv")

	res := f.merge()

	states := map[string]MergeMoveState{}
	for _, m := range res.Skipped {
		states[m.EpisodeID] = m.State
	}
	assert.Equal(t, map[string]MergeMoveState{"out": MergeMoveOutsideLibrary, "climb": MergeMoveOutsideLibrary, "dots": MergeMoveOutsideLibrary}, states)
	require.Len(t, res.Moved, 1)
	assert.True(t, exists(stray))
}

// A row whose file is gone from disk, or that names none, has nothing to move.
func TestMergeSeries_ARowWithoutItsFileIsNoFile(t *testing.T) {
	f := twoEntries(t)
	f.row("gone", "src-s2", 9, f.p(srcShow, "S02", "Show the long story S02E09.mkv"))
	require.NoError(t, f.items.Create(context.Background(), &library.MediaItem{ID: "bare", LibraryID: "lib1", Type: library.Episode,
		ParentID: "src-s2", Title: "bare"}))

	res := f.merge()

	states := map[string]MergeMoveState{}
	for _, m := range res.Skipped {
		states[m.EpisodeID] = m.State
	}
	assert.Equal(t, map[string]MergeMoveState{"gone": MergeMoveMissingFile, "bare": MergeMoveNoFile}, states)
	assert.False(t, res.SourceRemoved)
}

// A file named by its folders alone ("Season 2/03 - Title.mkv") keeps its
// name when the target's folder names the target; where it does not, no name
// can file it there and it stays.
func TestMergeSeries_AFileNamedByItsFolders(t *testing.T) {
	t.Run("the target folder names the show", func(t *testing.T) {
		f := newMergeFix(t)
		f.season("tgt-s2", "tgt", 2)
		f.episode("t1", "tgt-s2", 1, f.p(tgtShow, "Season 2", "01 - Pilot.mkv"))
		f.season("src-s2", "src", 2)
		f.episode("e3", "src-s2", 3, f.p(srcShow, "Season 2", "03 - Third.mkv"))

		res := f.merge()

		require.Len(t, res.Moved, 1)
		assert.Equal(t, f.p(tgtShow, "Season 2", "03 - Third.mkv"), res.Moved[0].To)
	})
	t.Run("the target folder names something else", func(t *testing.T) {
		f := newMergeFix(t)
		f.season("tgt-s2", "tgt", 2)
		f.episode("t1", "tgt-s2", 1, f.p("Shelf", "Season 2", "Show S02E01.mkv"))
		f.season("src-s2", "src", 2)
		from := f.p(srcShow, "Season 2", "03 - Third.mkv")
		f.episode("e3", "src-s2", 3, from)

		res := f.merge()

		require.Len(t, res.Skipped, 1)
		assert.Equal(t, MergeMoveUnreadableName, res.Skipped[0].State)
		assert.True(t, exists(from))
	})
}

// The entry cannot be written once the file has moved: the file and its
// subtitle go back, and the failure says so.
func TestMergeSeries_AnEntryThatCannotBeWrittenSendsTheFileBack(t *testing.T) {
	f := twoEntries(t)
	from := f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")
	f.items.ErrUpdate = errors.New("database is gone")

	res := f.merge()

	require.Len(t, res.Failed, 1)
	assert.Equal(t, "e3", res.Failed[0].EpisodeID)
	assert.Equal(t, from, res.Failed[0].From)
	require.ErrorIs(t, res.Failed[0].Err, ErrMergeEntry)
	assert.Empty(t, res.Moved)
	assert.False(t, res.SourceRemoved)
	assert.Equal(t, "e3", content(t, from), "the file is back where its entry says")
	assert.True(t, exists(f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.fr.srt")))
	assert.False(t, lexists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")))
	assert.False(t, lexists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.fr.srt")))
	f.items.ErrUpdate = nil
	e3 := f.get("e3")
	assert.Equal(t, from, e3.File.Path)
	assert.Equal(t, "src-s2", e3.ParentID)
}

// The file cannot go back either: the failure names where it is now.
func TestMergeSeries_AFileThatCannotGoBackIsNamed(t *testing.T) {
	f := twoEntries(t)
	to := f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")
	f.items.ErrUpdate = errors.New("database is gone")
	prev := rootPlace
	calls := 0
	rootPlace = func(r *os.Root, a, b string) error {
		calls++
		if b == filepath.Join(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv") {
			return os.ErrPermission
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	res := f.merge()

	require.Len(t, res.Failed, 1)
	var stranded *MergeStrandedError
	require.ErrorAs(t, res.Failed[0].Err, &stranded)
	assert.Equal(t, to, stranded.At)
	assert.Equal(t, "e3", content(t, to))
	assert.Positive(t, calls)
}

// A root pooled over two disks refuses the rename: the file is copied then
// removed, whole and with no partial left.
func TestMergeSeries_CopiesWhereARenameCannotCross(t *testing.T) {
	f := twoEntries(t)
	prev := rootPlace
	rootPlace = func(*os.Root, string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} }
	defer func() { rootPlace = prev }()

	res := f.merge()

	require.Empty(t, res.Failed)
	require.Len(t, res.Moved, 1)
	to := f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")
	assert.Equal(t, "e3", content(t, to))
	assert.False(t, lexists(to+partialSuffix))
	assert.False(t, lexists(f.p(srcShow)), "the original is removed once its copy is whole")
	assert.True(t, exists(f.p(tgtShow, "S02", "Show S02E03 - 1080P.fr.srt")))
}

// Two folders of one library: the file crosses from one root to the other.
func TestMergeSeries_AcrossTwoFoldersOfTheLibrary(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	f := newMergeFix(t, a, b)
	f.season("tgt-s2", "tgt", 2)
	f.episode("t1", "tgt-s2", 1, filepath.Join(b, tgtShow, "S02", "Show S02E01.mkv"))
	f.season("src-s2", "src", 2)
	f.episode("e3", "src-s2", 3, filepath.Join(a, srcShow, "S02", "Show the long story S02E03.mkv"))

	res := f.merge()

	require.Empty(t, res.Failed)
	require.Len(t, res.Moved, 1)
	to := filepath.Join(b, tgtShow, "S02", "Show S02E03.mkv")
	assert.Equal(t, to, res.Moved[0].To)
	assert.Equal(t, "e3", content(t, to))
	assert.False(t, lexists(filepath.Join(a, srcShow)))
	assert.True(t, exists(a), "a library folder is never removed, even empty")
}

// The disk of the target is not mounted: its library folder is there, empty.
// Files moved in would sit under the mount point, out of sight once it is back.
func TestMergeSeries_RefusesATargetWhoseDiskIsNotMounted(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	f := newMergeFix(t, a, b)
	f.season("tgt-s2", "tgt", 2)
	f.row("t1", "tgt-s2", 1, filepath.Join(b, tgtShow, "S02", "Show S02E01.mkv"))
	f.season("src-s2", "src", 2)
	from := filepath.Join(a, srcShow, "S02", "Show the long story S02E03.mkv")
	f.episode("e3", "src-s2", 3, from)

	_, err := f.svc.MergeSeries(context.Background(), "src", "tgt")

	var refused *MergeRefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, MergeNoFolder, refused.State)
	assert.True(t, exists(from))
	assert.False(t, lexists(filepath.Join(b, tgtShow)))
}

// A show whose files sit at the top of the library: emptied, the library's
// own folder stays, and so does a folder that still holds something.
func TestMergeSeries_NeverRemovesTheLibraryFolderNorAFolderInUse(t *testing.T) {
	f := newMergeFix(t)
	f.season("tgt-s2", "tgt", 2)
	f.episode("t1", "tgt-s2", 1, f.p(tgtShow, "S02", "Show S02E01.mkv"))
	f.season("src-s2", "src", 2)
	f.season("src-s3", "src", 3)
	f.episode("e3", "src-s2", 3, f.p("Show the long story S02E03.mkv"))
	f.episode("e31", "src-s3", 1, f.p(srcShow, "S03", "Show the long story S03E01.mkv"))
	touch(t, f.p(srcShow, "poster.jpg"))

	res := f.merge()

	require.Len(t, res.Moved, 2)
	assert.Equal(t, f.p(tgtShow, "Show S02E03.mkv"), f.get("e3").File.Path)
	assert.True(t, exists(f.root))
	assert.False(t, lexists(f.p(srcShow, "S03")))
	assert.True(t, exists(f.p(srcShow, "poster.jpg")), "what the merge did not move is not deleted")
}

// A scan of the library is running: the merge does not start underneath it.
func TestMergeSeries_WaitsForARunningScanThenGivesUp(t *testing.T) {
	f := twoEntries(t)
	prev := mergeScanWait
	mergeScanWait = 0
	defer func() { mergeScanWait = prev }()
	release, err := f.svc.scan.hold(context.Background(), "lib1", 0)
	require.NoError(t, err)

	_, err = f.svc.MergeSeries(context.Background(), "src", "tgt")
	require.ErrorIs(t, err, ErrScanInProgress)
	assert.True(t, exists(f.p(srcShow, "S02", "Show the long story S02E03 - 1080P.mkv")))

	release()
	require.Len(t, f.merge().Moved, 1)
	_, _, err = f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err, "the merge let go of the library")
}

// A season the target lacks, none of whose files could move: the season
// stays with the source, where its files still are.
func TestMergeSeries_ASeasonWhoseMovesAllFailGoesBack(t *testing.T) {
	f := twoEntries(t)
	f.season("src-s3", "src", 3)
	f.episode("e31", "src-s3", 1, f.p(srcShow, "S03", "Show the long story S03E01.mkv"))
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		if filepath.Base(a) == "Show the long story S03E01.mkv" {
			return os.ErrPermission
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	res := f.merge()

	require.Len(t, res.Failed, 1)
	require.ErrorIs(t, res.Failed[0].Err, os.ErrPermission)
	require.Len(t, res.Moved, 1, "one episode failing does not stop the others")
	s3 := f.get("src-s3")
	assert.Equal(t, "src", s3.ParentID)
	assert.Equal(t, "season:lib1:show the long story:3", s3.File.Fingerprint)
	assert.Equal(t, "src-s3", f.get("e31").ParentID)
	assert.False(t, res.SourceRemoved)
	assert.True(t, exists(f.p(srcShow, "S03", "Show the long story S03E01.mkv")))
}

// A season the target lacks, one of whose files cannot move: the episode
// that stayed keeps its row under the source, under a season of its number,
// and the source entry stays with what was matched to it.
func TestMergeSeries_AFailedEpisodeOfAJoiningSeasonStaysUnderTheSource(t *testing.T) {
	f := twoEntries(t)
	f.season("src-s3", "src", 3)
	f.episode("e31", "src-s3", 1, f.p(srcShow, "S03", "Show the long story S03E01.mkv"))
	stays := f.p(srcShow, "S03", "Show the long story S03E02.mkv")
	f.episode("e32", "src-s3", 2, stays)
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		if filepath.Base(a) == filepath.Base(stays) {
			return os.ErrPermission
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	res := f.merge()

	require.Len(t, res.Failed, 1)
	assert.Equal(t, "e32", res.Failed[0].EpisodeID)
	require.Len(t, res.Moved, 2)
	assert.False(t, res.SourceRemoved, "an episode failed: the source entry stays")
	require.True(t, f.has("src"))
	require.True(t, f.has("e32"), "deleting the source would take its episode rows with it")
	left := f.get(f.get("e32").ParentID)
	assert.Equal(t, "src", left.ParentID, "the episode whose file stayed is still under the source")
	assert.Equal(t, 3, *left.IndexNumber)
	assert.Equal(t, stays, f.get("e32").File.Path)
	assert.True(t, exists(stays))
	joined := f.get(f.get("e31").ParentID)
	assert.Equal(t, "tgt", joined.ParentID)
	assert.Equal(t, 3, *joined.IndexNumber)

	_, _, err := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err)
	assert.True(t, f.has("src"), "the scan finds the source entry it knew, not a new one")
	assert.Equal(t, left.ID, shared.MediaItemID(f.get("e32").ParentID))
}

// A file lands at the destination between the check and the move: it is
// never replaced.
func TestMoveRooted_AFileThatAppearsAtTheLastMomentIsNotReplaced(t *testing.T) {
	lib := t.TempDir()
	write(t, filepath.Join(lib, "a.mkv"), 4)
	root, err := os.OpenRoot(lib)
	require.NoError(t, err)
	defer root.Close()
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		require.NoError(t, os.WriteFile(filepath.Join(lib, b), []byte("someone else's"), 0o644))
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	require.ErrorIs(t, moveRooted(context.Background(), root, "a.mkv", root, "b.mkv"), ErrMergeTaken)

	assert.Equal(t, "someone else's", content(t, filepath.Join(lib, "b.mkv")))
	assert.True(t, exists(filepath.Join(lib, "a.mkv")))
}

// racingFolder is a library root where a file appears at the destination
// while a copy towards it is ending.
type racingFolder struct {
	*os.Root
	appear func()
}

func (r racingFolder) Chtimes(name string, atime, mtime time.Time) error {
	r.appear()
	return r.Root.Chtimes(name, atime, mtime)
}

// The same at the end of a copy across disks, minutes after the check.
func TestCopyAcross_AFileThatAppearsDuringTheCopyIsNotReplaced(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write(t, filepath.Join(a, "x.mkv"), 4)
	src, err := os.OpenRoot(a)
	require.NoError(t, err)
	defer src.Close()
	dstRoot, err := os.OpenRoot(b)
	require.NoError(t, err)
	defer dstRoot.Close()
	dst := racingFolder{Root: dstRoot, appear: func() {
		require.NoError(t, os.WriteFile(filepath.Join(b, "x.mkv"), []byte("someone else's"), 0o644))
	}}

	err = copyAcross(context.Background(), src, "x.mkv", dst, "x.mkv", false)

	require.ErrorIs(t, err, ErrMergeTaken)
	assert.Equal(t, "someone else's", content(t, filepath.Join(b, "x.mkv")))
	assert.True(t, exists(filepath.Join(a, "x.mkv")), "the original stays")
	assert.False(t, lexists(filepath.Join(b, "x.mkv"+partialSuffix)))
}

// noLinkFolder is a disk that refuses hard links.
type noLinkFolder struct{ *os.Root }

func (noLinkFolder) Link(string, string) error {
	return &os.LinkError{Op: "link", Err: syscall.EPERM}
}

// Where the disk has no hard links the move falls back on a rename behind a
// check, and still refuses a place that is taken.
func TestPlaceNoReplace_FallsBackOnARenameWhereLinksAreRefused(t *testing.T) {
	lib := t.TempDir()
	write(t, filepath.Join(lib, "a.mkv"), 4)
	write(t, filepath.Join(lib, "taken.mkv"), 9)
	root, err := os.OpenRoot(lib)
	require.NoError(t, err)
	defer root.Close()
	f := noLinkFolder{root}

	require.ErrorIs(t, placeNoReplace(f, "a.mkv", "taken.mkv"), ErrMergeTaken)
	require.NoError(t, placeNoReplace(f, "a.mkv", "b.mkv"))
	assert.True(t, exists(filepath.Join(lib, "b.mkv")))
	assert.False(t, lexists(filepath.Join(lib, "a.mkv")))
}

// A partial file at the destination that the merge did not write is someone
// else's: the place is taken, the file is not deleted.
func TestMergeSeries_AForeignPartialFileIsNotDeleted(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	f := newMergeFix(t, a, b)
	f.season("tgt-s2", "tgt", 2)
	f.episode("t1", "tgt-s2", 1, filepath.Join(b, tgtShow, "S02", "Show S02E01.mkv"))
	f.season("src-s2", "src", 2)
	from := filepath.Join(a, srcShow, "S02", "Show the long story S02E03.mkv")
	f.episode("e3", "src-s2", 3, from)
	foreign := filepath.Join(b, tgtShow, "S02", "Show S02E03.mkv"+partialSuffix)
	require.NoError(t, os.WriteFile(foreign, []byte("not ours"), 0o644))

	plan := f.preview()
	require.Len(t, plan.Moves, 1)
	assert.Equal(t, MergeMoveConflictPath, plan.Moves[0].State)
	res := f.merge()

	assert.Empty(t, res.Moved)
	assert.Equal(t, "not ours", content(t, foreign))
	assert.True(t, exists(from))
}

// What another writer changed on the episode while its file was moving (a
// title from the enricher, a probe) is kept: the merge writes the row as it
// is at that moment, with its new path and parent.
func TestMergeSeries_KeepsWhatWasWrittenToTheRowWhileItsFileMoved(t *testing.T) {
	f := twoEntries(t)
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		if filepath.Ext(a) == ".mkv" {
			row := f.get("e3")
			row.Title, row.Overview = "Enriched meanwhile", "An overview"
			require.NoError(t, f.items.Update(context.Background(), row))
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	require.Len(t, f.merge().Moved, 1)

	e3 := f.get("e3")
	assert.Equal(t, "Enriched meanwhile", e3.Title)
	assert.Equal(t, "An overview", e3.Overview)
	assert.Equal(t, "tgt-s2", e3.ParentID)
}

func TestSameWork_WithoutACommonID(t *testing.T) {
	mk := func(title string, year int, ids map[string]string) *library.MediaItem {
		it := &library.MediaItem{Title: title, Catalog: &library.MediaCatalog{ProviderIDs: ids}}
		if year != 0 {
			it.Catalog.Year = &year
		}
		return it
	}
	tmdb, imdb := map[string]string{"tmdb": "1"}, map[string]string{"imdb": "tt1"}
	for _, c := range []struct {
		name string
		a, b *library.MediaItem
		want bool
	}{
		{"two rows without a title", mk("", 2020, nil), mk("  ", 2020, nil), false},
		{"no title, no year, no id", &library.MediaItem{}, &library.MediaItem{}, false},
		{"same title, one only on TMDB, the other only on IMDb", mk("Show", 0, tmdb), mk("Show", 0, imdb), false},
		{"same title and year, ids that cannot be compared", mk("Show", 2020, tmdb), mk("Show", 2020, imdb), false},
		{"same title, year unknown on both, one matched", mk("Show", 0, tmdb), mk("Show", 0, nil), false},
		{"same title, year known on one side only", mk("Show", 2020, nil), mk("Show", 0, nil), false},
		{"same title, different years", mk("Show", 2020, nil), mk("Show", 2021, nil), false},
		{"same title and year, one matched", mk("Show", 2020, tmdb), mk("show", 2020, nil), true},
		{"same title and year, none matched", mk("Shów", 2020, nil), mk("SHOW", 2020, nil), true},
		{"same title, nobody knows the year, none matched", mk("Show", 0, nil), mk("Show", 0, nil), true},
		{"an unmatched short title against the matched long one", mk("Show", 0, nil), mk("Show: The Long Story", 2020, tmdb), false},
	} {
		assert.Equal(t, c.want, sameWork(c.a, c.b), c.name)
		assert.Equal(t, c.want, sameWork(c.b, c.a), c.name+" (the other way)")
	}
}

// The number a scan reads from the file name decides, not the row's: a row
// filed as episode 3 whose file says S02E01 collides with the target's
// S02E01, and a file that says season 3 goes to the target's season 3.
func TestMergeSeries_TheNumbersInTheFileNameDecide(t *testing.T) {
	f := twoEntries(t)
	clash := f.p(srcShow, "S02", "Show the long story S02E01.mkv")
	f.episode("stale", "src-s2", 7, clash)
	f.episode("misfiled", "src-s2", 4, f.p(srcShow, "S03", "Show the long story S03E04.mkv"))

	res := f.merge()

	require.Len(t, res.Skipped, 1)
	assert.Equal(t, MergeMove{EpisodeID: "stale", Season: 2, Episode: 1, From: clash, Size: 5, State: MergeMoveConflictEpisode}, res.Skipped[0])
	moved := map[string]MergeMove{}
	for _, m := range res.Moved {
		moved[m.EpisodeID] = m
	}
	require.Contains(t, moved, "misfiled")
	assert.Equal(t, 3, moved["misfiled"].Season)
	season := f.get(f.get("misfiled").ParentID)
	assert.Equal(t, "tgt", season.ParentID)
	assert.Equal(t, 3, *season.IndexNumber, "under the season its name states, where the scan would file it")
}

// A year written between the title and the marker is kept.
func TestMergeSeries_KeepsTheYearInTheFileName(t *testing.T) {
	f := newMergeFix(t)
	f.season("tgt-s1", "tgt", 1)
	f.episode("t1", "tgt-s1", 1, f.p(tgtShow, "S01", "Show (2019) S01E01.mkv"))
	f.season("src-s1", "src", 1)
	f.episode("e2", "src-s1", 2, f.p(srcShow, "S01", "Show the long story (2019) S01E02.mkv"))

	res := f.merge()

	require.Len(t, res.Moved, 1)
	assert.Equal(t, f.p(tgtShow, "S01", "Show (2019) S01E02.mkv"), res.Moved[0].To)
}

// A move that fails leaves no empty folder it made at the destination.
func TestMergeSeries_AFailedMoveLeavesNoFolderBehind(t *testing.T) {
	f := twoEntries(t)
	f.season("src-s4", "src", 4)
	f.episode("e41", "src-s4", 1, f.p(srcShow, "S04", "Show the long story S04E01.mkv"))
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		if filepath.Base(a) == "Show the long story S04E01.mkv" {
			return os.ErrPermission
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	res := f.merge()

	require.Len(t, res.Failed, 1)
	assert.False(t, lexists(f.p(tgtShow, "S04")), "the folder made for the file that did not come")
	assert.True(t, exists(f.p(tgtShow, "S02")))
}

// A merge cut short by a fault says what it had already moved, so the
// caller can still record it.
func TestMergeSeries_AFaultMidwayStillReportsWhatMoved(t *testing.T) {
	f := twoEntries(t)
	f.episode("e4", "src-s2", 4, f.p(srcShow, "S02", "Show the long story S02E04.mkv"))
	prev := rootPlace
	rootPlace = func(r *os.Root, a, b string) error {
		if filepath.Base(a) == "Show the long story S02E04.mkv" {
			panic("disk driver gave up")
		}
		return prev(r, a, b)
	}
	defer func() { rootPlace = prev }()

	var res MergeResult
	var err error
	require.NotPanics(t, func() { res, err = f.svc.MergeSeries(context.Background(), "src", "tgt") })

	require.Error(t, err)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, "e3", res.Moved[0].EpisodeID)
	_, _, scanErr := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, scanErr, "the library is not left locked")
}

// A row whose file is gone from disk is a missing file, said before any
// conflict: what vanished is not a duplicate of what the target holds.
func TestMergeSeries_AVanishedFileIsMissingNotAConflict(t *testing.T) {
	f := twoEntries(t)
	gone := f.p(srcShow, "S02", "Show the long story S02E01.mkv") // the target has S02E01
	f.row("gone", "src-s2", 1, gone)

	plan := f.preview()

	assert.Equal(t, "lib1", plan.LibraryID)
	states := map[string]MergeMove{}
	for _, m := range plan.Moves {
		states[m.EpisodeID] = m
	}
	assert.Equal(t, MergeMove{EpisodeID: "gone", Season: 2, Episode: 1, From: gone, State: MergeMoveMissingFile}, states["gone"])
	assert.Equal(t, MergeMoveOK, states["e3"].State)
}

// The other way round: an episode of the target whose file is gone does not
// hold its place. The source's episode moves in, and the scan that follows
// drops the stale row: one episode is left for that number.
func TestMergeSeries_AVanishedTargetEpisodeDoesNotHoldItsPlace(t *testing.T) {
	f := twoEntries(t)
	f.row("stale", "tgt-s2", 3, f.p(tgtShow, "S02", "Show S02E03 - 720P.mkv")) // no file on disk

	res := f.merge()

	require.Empty(t, res.Skipped)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, "tgt-s2", f.get("e3").ParentID)

	_, _, err := f.svc.ScanLibrary(context.Background(), "lib1")
	require.NoError(t, err)
	var third []string
	for _, it := range f.items.All() {
		if it.ParentID == "tgt-s2" && it.IndexNumber != nil && *it.IndexNumber == 3 {
			third = append(third, string(it.ID))
		}
	}
	assert.Equal(t, []string{"e3"}, third, "the scan dropped the row whose file is gone and kept the one that moved in")
}

// The destination is the very path a stale row of the library still names:
// moving there would leave two rows on one file, which no scan undoes.
func TestMergeSeries_APathAnotherRowStillNamesIsTaken(t *testing.T) {
	f := twoEntries(t)
	f.row("stale", "tgt-s2", 3, f.p(tgtShow, "S02", "Show S02E03 - 1080P.mkv")) // no file on disk

	plan := f.preview()

	require.Len(t, plan.Moves, 1)
	assert.Equal(t, MergeMoveConflictPath, plan.Moves[0].State)
	assert.Empty(t, f.merge().Moved)
}

func TestMergeSeries_LibraryIDOnlyWhenBothAreSeriesOfOneLibrary(t *testing.T) {
	f := twoEntries(t)
	ctx := context.Background()
	require.NoError(t, f.items.Create(ctx, &library.MediaItem{ID: "film", LibraryID: "lib1", Type: library.MovieItem, Title: "Film"}))
	require.NoError(t, f.items.Create(ctx, &library.MediaItem{ID: "far", LibraryID: "lib2", Type: library.Series, Title: "Far"}))
	f.series("other", "Other show", "77")
	for pair, want := range map[[2]string]string{
		{"src", "tgt"}: "lib1", {"other", "tgt"}: "lib1", {"src", "src"}: "lib1",
		{"ghost", "tgt"}: "", {"film", "tgt"}: "", {"far", "tgt"}: "",
	} {
		plan, err := f.svc.PreviewMergeSeries(ctx, pair[0], pair[1])
		require.NoError(t, err)
		assert.Equal(t, want, plan.LibraryID, "%v (%s)", pair, plan.State)
	}
}

// The trash takes an episode as it takes a film: the file and its subtitle
// go to the library trash and the episode leaves at once. Its season and
// series stay until the next scan, which removes them once they hold
// nothing. Restoring the file and scanning brings the episode back, as a
// new entry.
func TestTrashMediaItems_TakesAnEpisodeAndRestoreBringsItBack(t *testing.T) {
	f := newMergeFix(t)
	f.season("tgt-s2", "tgt", 2)
	video := f.p(tgtShow, "S02", "Show S02E01.mkv")
	f.episode("t1", "tgt-s2", 1, video)
	touch(t, f.p(tgtShow, "S02", "Show S02E01.fr.srt"))
	ctx := context.Background()

	out, err := f.svc.TrashMediaItems(ctx, []string{"t1"})

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.NoError(t, out[0].Err)
	trashed := filepath.Join(f.root, TrashDirName, tgtShow, "S02", "Show S02E01.mkv")
	assert.Equal(t, trashed, out[0].Result.TrashedPath)
	assert.True(t, exists(trashed))
	assert.True(t, exists(filepath.Join(f.root, TrashDirName, tgtShow, "S02", "Show S02E01.fr.srt")))
	assert.False(t, exists(video))
	assert.False(t, f.has("t1"), "the episode leaves at once")
	assert.True(t, f.has("tgt-s2"), "its season stays until a scan")
	assert.True(t, f.has("tgt"))

	_, _, err = f.svc.ScanLibrary(ctx, "lib1")
	require.NoError(t, err)
	t.Logf("after a scan: season kept=%v series kept=%v", f.has("tgt-s2"), f.has("tgt"))

	restored, libID, err := f.svc.RestoreTrashedFile(ctx, trashed)
	require.NoError(t, err)
	assert.Equal(t, video, restored)
	assert.Equal(t, "lib1", libID)
	assert.True(t, exists(f.p(tgtShow, "S02", "Show S02E01.fr.srt")))
	waitFor(t, func() bool {
		for _, it := range f.items.All() {
			if it.Type == library.Episode && it.File != nil && it.File.Path == video {
				return true
			}
		}
		return false
	})
	for _, it := range f.items.All() {
		if it.Type == library.Episode && it.File != nil && it.File.Path == video {
			assert.NotEqual(t, "t1", string(it.ID), "a new entry: the old one's history is not restored")
			season := f.get(it.ParentID)
			assert.Equal(t, library.Season, season.Type)
			assert.Equal(t, library.Series, f.get(season.ParentID).Type)
		}
	}
}
