package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"github.com/google/uuid"
)

// Merging two entries of one series. A library holds a series twice when its
// files name it two ways ("Show S02E01" and "Show the long title S02E02"):
// the scan groups episodes by the show title it reads from each file, so two
// titles are two entries. A merge moves the files of one entry into the
// other's folder, under a name the scan reads as the other's, and files each
// episode under the other's season. The episode keeps its row, so its watch
// history, streams and chapters follow it.

// MergeState says whether two entries can be merged.
type MergeState string

const (
	MergeOK               MergeState = "ok"
	MergeNotFound         MergeState = "not_found"
	MergeNotSeries        MergeState = "not_series"
	MergeSameEntry        MergeState = "same_entry"
	MergeDifferentLibrary MergeState = "different_library"
	MergeDifferentSeries  MergeState = "different_series"
	MergeNoFolder         MergeState = "no_folder"
)

// MergeMoveState says whether one episode of the source moves.
type MergeMoveState string

const (
	MergeMoveOK              MergeMoveState = "ok"
	MergeMoveConflictEpisode MergeMoveState = "conflict_episode"
	MergeMoveConflictPath    MergeMoveState = "conflict_path"
	MergeMoveNoFile          MergeMoveState = "no_file"
	// MergeMoveMissingFile is an entry that names a file no longer on disk:
	// the library was tidied by hand and not scanned since.
	MergeMoveMissingFile    MergeMoveState = "missing_file"
	MergeMoveOutsideLibrary MergeMoveState = "outside_library"
	// MergeMoveUnreadableName is a file no name can file under the target:
	// the scan would read another show from it, where it would land, and
	// split the series again.
	MergeMoveUnreadableName MergeMoveState = "unreadable_name"
)

// MergeSide is one of the two entries.
type MergeSide struct {
	ID    string
	Title string
	Year  int
	// Folder is the show's own folder, the one most of its episode files
	// name; empty when it has no file under its library's folders.
	Folder string
	// Episodes counts the episodes that have a file.
	Episodes int
}

// MergeMove is one episode of the source and where it goes.
type MergeMove struct {
	EpisodeID string
	Season    int
	Episode   int
	From      string
	To        string
	Size      int64
	// Companions counts the subtitles and .nfo that move with the file.
	Companions int
	State      MergeMoveState
}

// MergePlan is what a merge would do.
type MergePlan struct {
	State MergeState
	// LibraryID is the library both entries are in; empty when they are
	// not two series of one library.
	LibraryID string
	Source    MergeSide
	Target    MergeSide
	Moves     []MergeMove
}

// MergeFailure is an episode whose move was planned and did not happen.
type MergeFailure struct {
	EpisodeID string
	From      string
	Err       error
}

// MergeResult is what a merge did.
type MergeResult struct {
	Moved   []MergeMove
	Skipped []MergeMove
	Failed  []MergeFailure
	// SourceRemoved is true when the source entry held nothing more and left
	// the library.
	SourceRemoved bool
}

// MergeRefusedError is a merge the two entries do not allow.
type MergeRefusedError struct{ State MergeState }

func (e *MergeRefusedError) Error() string { return "series merge refused: " + string(e.State) }

// ErrMergeNotRefiled is a file moved and its entry repointed, but still
// filed under the source: the target's season could not be written. The next
// scan files it by its name.
var ErrMergeNotRefiled = errors.New("the file moved but its entry is still under the source entry")

// errMergeRowChanged is an entry that no longer names the file the plan read.
var errMergeRowChanged = errors.New("the entry changed while its file was moving")

// ErrMergeEntry is a file moved, its entry not updated, and the file moved
// back: nothing changed for that episode.
var ErrMergeEntry = errors.New("the entry could not be updated, the file was moved back")

// MergeStrandedError is the one outcome that needs a hand: the file is at its
// destination, its entry could not be updated and the file could not be
// moved back. The next scan of the library repoints the entry.
type MergeStrandedError struct {
	At  string
	Err error
}

func (e *MergeStrandedError) Error() string {
	return fmt.Sprintf("the file is now at %s and its entry could not be updated: %v", e.At, e.Err)
}

func (e *MergeStrandedError) Unwrap() error { return e.Err }

// mergeScanWait is how long a merge waits for a running scan of the library
// to end before it gives up.
var mergeScanWait = 20 * time.Second

// rootPlace moves a file inside one library root, never onto another; tests
// swap it to stand in for a root pooled over two disks.
var rootPlace = func(r *os.Root, from, to string) error { return placeNoReplace(r, from, to) }

// WithItemInvalidator is told every item a merge rewrote, so a read cache
// drops it instead of serving the old path until it expires.
func (s *CommandService) WithItemInvalidator(invalidate func(shared.MediaItemID)) {
	s.itemChanged = invalidate
}

type companionMove struct{ from, to string }

// plannedMove is a MergeMove with what the move itself needs.
type plannedMove struct {
	MergeMove
	item       *library.MediaItem
	season     *library.MediaItem // nil: the episode hangs under the series
	showFolder string
	companions []companionMove
	// fileMoved: the file is at To and the entry says so. pending: the entry
	// still hangs under its source season, the target having none of that
	// number until the season's moves are all known.
	fileMoved, pending bool
	err                error
}

type mergeEpisode struct {
	item, season *library.MediaItem
	seasonNum    int
}

// mergeWork is a plan with the rows it was made from.
type mergeWork struct {
	plan           MergePlan
	lib            *library.Library
	source, target *library.MediaItem
	children       map[string][]*library.MediaItem
	targetKey      string
	targetShow     string
	targetSeasons  map[int]*library.MediaItem
	moves          []plannedMove
	seasonErrs     map[int]error
	// named are the file paths the library's entries name, on disk or not.
	named map[string]bool
	roots map[string]*os.Root
}

// PreviewMergeSeries says what MergeSeries would do with these two entries,
// from the rows and the disk as they are now. Nothing changes.
func (s *CommandService) PreviewMergeSeries(ctx context.Context, sourceID, targetID string) (MergePlan, error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.PreviewMergeSeries")
	defer span.End()
	w, err := s.planMerge(ctx, sourceID, targetID)
	if err != nil {
		return MergePlan{}, fmt.Errorf("CommandService.PreviewMergeSeries: %w", err)
	}
	return w.plan, nil
}

// MergeSeries moves every episode of the source entry that can move into the
// target entry: the file and its subtitles and .nfo into the target's folder,
// the episode under the target's season of the same number. It plans again
// from the current state, the same way the preview does. One episode failing
// does not stop the others. The source's seasons and the source itself leave
// the library once empty, and so do the folders the moves emptied.
//
// A scan of the library is kept out meanwhile: it would file a moved file
// before its entry says where it went.
func (s *CommandService) MergeSeries(ctx context.Context, sourceID, targetID string) (res MergeResult, err error) {
	ctx, span := tracing.StartSpan(ctx, "app.library.MergeSeries")
	defer span.End()
	// A merge the administrator confirmed ends even if the page is closed.
	ctx = context.WithoutCancel(ctx)
	first, err := s.planMerge(ctx, sourceID, targetID)
	if err != nil {
		return MergeResult{}, fmt.Errorf("CommandService.MergeSeries: %w", err)
	}
	if first.plan.State != MergeOK {
		return MergeResult{}, &MergeRefusedError{State: first.plan.State}
	}
	release, err := s.scan.hold(ctx, string(first.lib.ID), mergeScanWait)
	if err != nil {
		return MergeResult{}, fmt.Errorf("CommandService.MergeSeries: %w", err)
	}
	defer release()
	// Planned again now that no scan can move a row underneath.
	w, err := s.planMerge(ctx, sourceID, targetID)
	if err != nil {
		return MergeResult{}, fmt.Errorf("CommandService.MergeSeries: %w", err)
	}
	if w.plan.State != MergeOK {
		return MergeResult{}, &MergeRefusedError{State: w.plan.State}
	}
	defer w.closeRoots()
	// A fault midway still answers with what moved, for the caller's record.
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "library: series merge interrupted", slog.String("source", sourceID),
				slog.String("target", targetID), slog.Any("panic", r))
			res, err = w.result(), fmt.Errorf("CommandService.MergeSeries: interrupted: %v", r)
		}
	}()

	for i := range w.moves {
		if m := &w.moves[i]; m.State == MergeMoveOK {
			m.err = s.mergeOne(ctx, w, m)
		}
	}
	s.settleSeasons(ctx, w)
	res = w.result()
	for i := range w.moves {
		if m := &w.moves[i]; m.err != nil {
			slog.WarnContext(ctx, "library: episode not merged", slog.String("mediaItemID", m.EpisodeID),
				slog.String("from", m.From), slog.String("to", m.To), slog.Any("err", m.err))
		}
	}
	res.SourceRemoved = s.dropEmptySource(ctx, w, len(res.Failed) > 0)
	for i := range w.moves {
		if m := &w.moves[i]; m.fileMoved {
			w.removeEmptyFolders(m)
		}
	}
	if s.itemChanged != nil {
		s.itemChanged(w.source.ID)
		s.itemChanged(w.target.ID)
	}
	slog.InfoContext(ctx, "library: series entries merged", slog.String("source", sourceID), slog.String("target", targetID),
		slog.Int("moved", len(res.Moved)), slog.Int("skipped", len(res.Skipped)), slog.Int("failed", len(res.Failed)),
		slog.Bool("sourceRemoved", res.SourceRemoved))
	return res, nil
}

// result sorts the planned moves by what became of each, in plan order.
func (w *mergeWork) result() MergeResult {
	var res MergeResult
	for i := range w.moves {
		m := &w.moves[i]
		switch {
		case m.State != MergeMoveOK:
			res.Skipped = append(res.Skipped, m.MergeMove)
		case m.err != nil:
			res.Failed = append(res.Failed, MergeFailure{EpisodeID: m.EpisodeID, From: m.From, Err: m.err})
		case m.fileMoved:
			res.Moved = append(res.Moved, m.MergeMove)
		}
	}
	return res
}

// planMerge is the one reading of the two entries the preview and the merge
// share.
func (s *CommandService) planMerge(ctx context.Context, sourceID, targetID string) (*mergeWork, error) {
	w := &mergeWork{seasonErrs: map[int]error{}, roots: map[string]*os.Root{}}
	w.plan.Source.ID, w.plan.Target.ID = sourceID, targetID
	var err error
	if w.source, err = s.mergeEntry(ctx, sourceID, &w.plan.Source); err != nil {
		return nil, err
	}
	if w.target, err = s.mergeEntry(ctx, targetID, &w.plan.Target); err != nil {
		return nil, err
	}
	switch {
	case w.source == nil || w.target == nil:
		w.plan.State = MergeNotFound
	case w.source.Type != library.Series || w.target.Type != library.Series:
		w.plan.State = MergeNotSeries
	case w.source.ID == w.target.ID:
		w.plan.State = MergeSameEntry
	case w.source.LibraryID != w.target.LibraryID:
		w.plan.State = MergeDifferentLibrary
	}
	if w.plan.State == "" || w.plan.State == MergeSameEntry {
		w.plan.LibraryID = string(w.source.LibraryID)
	}
	if w.plan.State != "" {
		return w, nil
	}
	if w.lib, err = s.scan.libQueries.GetByID(ctx, w.source.LibraryID); err != nil {
		return nil, fmt.Errorf("library: %w", err)
	}
	all, err := s.mediaItems.ListByLibraryID(ctx, w.source.LibraryID)
	if err != nil {
		return nil, fmt.Errorf("list library: %w", err)
	}
	w.children = make(map[string][]*library.MediaItem)
	w.named = make(map[string]bool)
	for _, it := range all {
		if it == nil {
			continue
		}
		if it.ParentID != "" {
			w.children[it.ParentID] = append(w.children[it.ParentID], it)
		}
		if it.File != nil && it.File.Path != "" {
			w.named[it.File.Path] = true
		}
	}
	sourceEps, targetEps := w.episodesOf(w.source), w.episodesOf(w.target)
	w.plan.Source.Folder, w.plan.Source.Episodes = s.showFolder(w.lib, sourceEps)
	w.plan.Target.Folder, w.plan.Target.Episodes = s.showFolder(w.lib, targetEps)
	switch {
	case !sameWork(w.source, w.target):
		w.plan.State = MergeDifferentSeries
	case w.plan.Target.Folder == "", emptyFolder(libraryRootOf(w.lib.Paths, w.plan.Target.Folder)):
		// An empty library folder that should hold the target is a disk not
		// mounted: the files would land under the mount point.
		w.plan.State = MergeNoFolder
	}
	if w.plan.State != "" {
		return w, nil
	}
	w.plan.State = MergeOK
	w.targetShow = w.target.ScanTitle
	if w.targetShow == "" {
		w.targetShow = w.target.Title
	}
	w.targetKey = normShowKey(w.targetShow)
	w.targetSeasons = map[int]*library.MediaItem{}
	for _, c := range w.children[string(w.target.ID)] {
		if c.Type == library.Season {
			w.targetSeasons[indexOf(c)] = c
		}
	}
	held := map[[2]int]bool{}
	for _, ep := range targetEps {
		// An episode of the target whose file is gone holds no place: the
		// next scan drops its row.
		if p := filePath(ep.item); p != "" && fileGone(p) {
			continue
		}
		if season, number, numbered := s.numbersOf(w.lib, ep); numbered {
			held[[2]int{season, number}] = true
		}
	}
	taken := map[string]bool{}
	for _, ep := range sourceEps {
		m := s.planMove(w, ep, held, taken)
		w.moves = append(w.moves, m)
		w.plan.Moves = append(w.plan.Moves, m.MergeMove)
	}
	return w, nil
}

// mergeEntry reads one side; a missing row is a nil item, not an error.
func (s *CommandService) mergeEntry(ctx context.Context, id string, side *MergeSide) (*library.MediaItem, error) {
	it, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(id))
	if errors.Is(err, shared.ErrNotFound) {
		return nil, nil //nolint:nilnil // absent is an answer here, told by the plan's state
	}
	if err != nil {
		return nil, err
	}
	side.Title = it.Title
	if it.Catalog != nil && it.Catalog.Year != nil {
		side.Year = *it.Catalog.Year
	}
	return it, nil
}

// sameWork tells two entries of one show from two shows. An id both carry
// decides alone: the same TMDB id, else the same IMDb id. Without one, the
// titles must be the same (case and accents aside, and not empty), the two
// must not each be matched to something the other cannot be compared with,
// and the years must be known and equal. Two entries nobody matched and
// nobody dated count as one show on their title alone: nothing else is known
// of them, and the administrator names both.
func sameWork(a, b *library.MediaItem) bool {
	ids := func(it *library.MediaItem) map[string]string {
		if it.Catalog == nil {
			return nil
		}
		return it.Catalog.ProviderIDs
	}
	matched := func(it *library.MediaItem) bool {
		return ids(it)["tmdb"] != "" || ids(it)["imdb"] != ""
	}
	year := func(it *library.MediaItem) int {
		if it.Catalog == nil || it.Catalog.Year == nil {
			return 0
		}
		return *it.Catalog.Year
	}
	for _, provider := range []string{"tmdb", "imdb"} {
		if x, y := ids(a)[provider], ids(b)[provider]; x != "" && y != "" {
			return x == y
		}
	}
	title := library.FoldTitle(a.Title)
	if title == "" || title != library.FoldTitle(b.Title) || (matched(a) && matched(b)) {
		return false
	}
	if year(a) == 0 && year(b) == 0 {
		return !matched(a) && !matched(b)
	}
	return year(a) == year(b)
}

func filePath(it *library.MediaItem) string {
	if it == nil || it.File == nil {
		return ""
	}
	return it.File.Path
}

// emptyFolder reports a folder that is there with nothing in it, or not there.
func emptyFolder(path string) bool {
	d, err := os.Open(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	defer d.Close()
	_, err = d.Readdirnames(1)
	return errors.Is(err, io.EOF)
}

// fileGone reports a path proven absent; a path that cannot be read is not.
func fileGone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func indexOf(it *library.MediaItem) int {
	if it == nil || it.IndexNumber == nil {
		return 0
	}
	return *it.IndexNumber
}

// numbersOf is the season and episode a scan files an episode under: the
// ones its file name states, as the scanner reads it, else the row's. A scan
// goes by the name, so a row misfiled by an older parse is planned where the
// next scan would put it.
func (s *CommandService) numbersOf(lib *library.Library, ep mergeEpisode) (season, number int, numbered bool) {
	season, number, numbered = ep.seasonNum, indexOf(ep.item), ep.item.IndexNumber != nil
	if ep.item.File == nil || ep.item.File.Path == "" {
		return season, number, numbered
	}
	p := ep.item.File.Path
	if filepath.Clean(p) != p || libraryRootOf(lib.Paths, p) == "" {
		return season, number, numbered
	}
	read := s.scan.scanner.PlaceEpisode(p)
	if read.Season != nil {
		season = *read.Season
	}
	if read.Episode != nil {
		number, numbered = *read.Episode, true
	}
	return season, number, numbered
}

// episodesOf lists a series' episodes, those of its seasons and those that
// hang directly under it, in season, episode and path order.
func (w *mergeWork) episodesOf(series *library.MediaItem) []mergeEpisode {
	var out []mergeEpisode
	for _, c := range w.children[string(series.ID)] {
		switch c.Type {
		case library.Episode:
			out = append(out, mergeEpisode{item: c})
		case library.Season:
			for _, e := range w.children[string(c.ID)] {
				if e.Type == library.Episode {
					out = append(out, mergeEpisode{item: e, season: c, seasonNum: indexOf(c)})
				}
			}
		}
	}
	path := func(ep mergeEpisode) string {
		if ep.item.File == nil {
			return ""
		}
		return ep.item.File.Path
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.seasonNum != b.seasonNum {
			return a.seasonNum < b.seasonNum
		}
		if (a.item.IndexNumber == nil) != (b.item.IndexNumber == nil) {
			return b.item.IndexNumber == nil
		}
		if indexOf(a.item) != indexOf(b.item) {
			return indexOf(a.item) < indexOf(b.item)
		}
		if path(a) != path(b) {
			return path(a) < path(b)
		}
		return a.item.ID < b.item.ID
	})
	return out
}

// showFolder is the folder most of the episode files call their show's, as
// the scanner reads each path, and the count of episodes that have a file.
// Only files under the library's folders vote.
func (s *CommandService) showFolder(lib *library.Library, eps []mergeEpisode) (string, int) {
	votes := map[string]int{}
	files := 0
	for _, ep := range eps {
		if ep.item.File == nil || ep.item.File.Path == "" {
			continue
		}
		files++
		p := ep.item.File.Path
		if filepath.Clean(p) != p || libraryRootOf(lib.Paths, p) == "" {
			continue
		}
		votes[s.scan.scanner.PlaceEpisode(p).ShowFolder]++
	}
	best := ""
	for folder, n := range votes {
		if folder == "" {
			continue
		}
		if best == "" || n > votes[best] || (n == votes[best] && folder < best) {
			best = folder
		}
	}
	return best, files
}

// planMove decides one episode: where its file goes and whether it may.
func (s *CommandService) planMove(w *mergeWork, ep mergeEpisode, held map[[2]int]bool, taken map[string]bool) plannedMove {
	m := plannedMove{item: ep.item, season: ep.season}
	m.EpisodeID, m.Season, m.Episode = string(ep.item.ID), ep.seasonNum, indexOf(ep.item)
	if ep.item.File == nil || ep.item.File.Path == "" {
		m.State = MergeMoveNoFile
		return m
	}
	from := ep.item.File.Path
	m.From, m.Size = from, ep.item.File.Size
	root := libraryRootOf(w.lib.Paths, from)
	if root == "" || filepath.Clean(from) != from {
		m.State = MergeMoveOutsideLibrary
		return m
	}
	season, number, numbered := s.numbersOf(w.lib, ep)
	m.Season, m.Episode = season, number
	// Before any conflict: a file that vanished is not a duplicate.
	if fileGone(from) {
		m.State = MergeMoveMissingFile
		return m
	}
	if numbered && held[[2]int{season, number}] {
		m.State = MergeMoveConflictEpisode
		return m
	}
	was := s.scan.scanner.PlaceEpisode(from)
	m.showFolder = was.ShowFolder
	destDir := w.plan.Target.Folder
	if dir := filepath.Dir(from); dir != was.ShowFolder {
		destDir = filepath.Join(destDir, filepath.Base(dir))
	}
	name, readable := s.mergeName(w, from, destDir, was)
	m.To = filepath.Join(destDir, name)
	info, err := os.Lstat(from)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		m.State, m.To = MergeMoveMissingFile, ""
		return m
	case err != nil || !info.Mode().IsRegular() || !realFolders(root, filepath.Dir(from), false):
		// A link in place of the file or of a folder above it: what would
		// move is not what the library shows.
		m.State = MergeMoveOutsideLibrary
		return m
	}
	destRoot := libraryRootOf(w.lib.Paths, m.To)
	if destRoot == "" || !realFolders(destRoot, destDir, true) {
		m.State = MergeMoveOutsideLibrary
		return m
	}
	if !readable {
		m.State = MergeMoveUnreadableName
		return m
	}
	if m.To == from {
		// Already where it belongs: only the entry is refiled.
		m.State = MergeMoveOK
		return m
	}
	oldStem, newStem := stem(filepath.Base(from)), stem(name)
	for _, c := range companionNames(filepath.Dir(from), filepath.Base(from)) {
		m.companions = append(m.companions, companionMove{from: c, to: newStem + c[len(oldStem):]})
	}
	m.Companions = len(m.companions)
	// A partial copy beside the destination is someone's file in the making.
	dests := []string{m.To, m.To + partialSuffix}
	for _, c := range m.companions {
		dests = append(dests, filepath.Join(destDir, c.to))
	}
	for _, d := range dests {
		// A path another entry still names, its file gone or not, is taken
		// too: two entries on one file is a state no scan undoes.
		if _, lErr := os.Lstat(d); lErr == nil || !errors.Is(lErr, fs.ErrNotExist) || taken[d] || w.named[d] {
			m.State = MergeMoveConflictPath
			return m
		}
	}
	for _, d := range dests {
		taken[d] = true
	}
	m.State = MergeMoveOK
	return m
}

func stem(name string) string { return name[:len(name)-len(filepath.Ext(name))] }

// companionNames lists the subtitles and .nfo beside a video, regular files
// only.
func companionNames(dir, video string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return companionsOf(names, video)
}

// mergeName picks the name a file takes in the target's folder: its own when
// the scan reads the target's show from it there, else its own with the
// target's show title in place of the one it states. False when neither
// does: the file would be filed under another series at the next scan.
func (s *CommandService) mergeName(w *mergeWork, from, destDir string, was library.EpisodePlacement) (string, bool) {
	sc := s.scan.scanner
	fits := func(name string) bool {
		p := sc.PlaceEpisode(filepath.Join(destDir, name))
		return normShowKey(p.Show) == w.targetKey && sameNumber(p.Season, was.Season) && sameNumber(p.Episode, was.Episode)
	}
	name := filepath.Base(from)
	if fits(name) {
		return name, true
	}
	for _, renamed := range sc.RetitleEpisode(name, w.targetShow) {
		if filepath.Base(renamed) == renamed && fits(renamed) {
			return renamed, true
		}
	}
	return name, false
}

func sameNumber(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// realFolders reports that every folder from root down to dir is a folder and
// no link (root itself is the administrator's choice and may be one). With
// mayMiss, folders not made yet are fine: nothing can hide below them.
func realFolders(root, dir string, mayMiss bool) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if outside(rel) {
		return false
	}
	p := root
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		info, lErr := os.Lstat(p)
		if errors.Is(lErr, fs.ErrNotExist) && mayMiss {
			return true
		}
		if lErr != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// root opens the library root a path lies under, once per merge.
func (w *mergeWork) root(path string) (*os.Root, string, error) {
	base := libraryRootOf(w.lib.Paths, path)
	if base == "" {
		return nil, "", ErrTrashOutsideLibrary
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || outside(rel) {
		return nil, "", ErrTrashOutsideLibrary
	}
	if r, ok := w.roots[base]; ok {
		return r, rel, nil
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return nil, "", err
	}
	w.roots[base] = r
	return r, rel, nil
}

func (w *mergeWork) closeRoots() {
	for base, r := range w.roots {
		if err := r.Close(); err != nil {
			slog.Debug("library: close library folder", slog.String("folder", base), slog.Any("err", err))
		}
	}
}

// moveRooted moves one file from a library root to another, or within one,
// through the roots themselves: no link on the way can take either end out
// of the library. It never replaces a file, nor a partial copy it did not
// write. Two roots are two disks as far as a rename goes, so the file is
// copied then removed, as within a root pooled over several disks.
func moveRooted(ctx context.Context, src *os.Root, from string, dst *os.Root, to string) error {
	info, err := src.Lstat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: not a regular file", ErrTrashOutsideLibrary)
	}
	if _, lErr := dst.Lstat(to); lErr == nil {
		return ErrMergeTaken
	} else if !errors.Is(lErr, fs.ErrNotExist) {
		return lErr
	}
	if dir := filepath.Dir(to); dir != "." {
		if mkErr := dst.MkdirAll(dir, 0o755); mkErr != nil {
			return fmt.Errorf("create the destination folder: %w", mkErr)
		}
	}
	if src == dst {
		err = rootPlace(src, from, to)
		if err == nil || !errors.Is(err, syscall.EXDEV) {
			return err
		}
	}
	return copyAcross(ctx, src, from, dst, to, false)
}

// missingFolders lists, top first, the folders of dir that do not exist yet
// in root: the ones a move is about to make.
func missingFolders(root *os.Root, dir string) []string {
	var missing []string
	for d := dir; d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
		if _, err := root.Lstat(d); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		missing = append([]string{d}, missing...)
	}
	return missing
}

// removeFolders removes folders listed top first, deepest first, each only
// if empty.
func removeFolders(root *os.Root, folders []string) {
	for _, folder := range slices.Backward(folders) {
		if root.Remove(folder) != nil {
			return
		}
	}
}

// mergeOne moves one episode: the file, its companions, then the entry. The
// entry is read again right before it is written, so what another writer
// stored while the file was moving is kept. An entry that cannot be written
// sends the files back. Under a season the target does not have yet, the
// entry keeps its source season for now: settleSeasons files it once every
// move of that season is known.
func (s *CommandService) mergeOne(ctx context.Context, w *mergeWork, m *plannedMove) error {
	parent := ""
	switch {
	case m.season == nil:
		parent = string(w.target.ID)
	case w.targetSeasons[m.Season] != nil:
		parent = string(w.targetSeasons[m.Season].ID)
	}
	undo := func() error { return nil }
	if m.To != m.From {
		var err error
		if undo, err = w.moveFiles(ctx, m); err != nil {
			return err
		}
	}
	row, upErr := s.mediaItems.GetByID(ctx, shared.MediaItemID(m.EpisodeID))
	if upErr == nil && (row.File == nil || row.File.Path != m.From) {
		upErr = errMergeRowChanged
	}
	if upErr == nil {
		row.File.Path, row.UpdatedAt = m.To, time.Now()
		if parent != "" {
			row.ParentID = parent
		}
		upErr = s.mediaItems.Update(ctx, row)
	}
	if upErr != nil {
		if backErr := undo(); backErr != nil {
			slog.ErrorContext(ctx, "library: merged file could not be moved back after its entry failed to update",
				slog.String("mediaItemID", m.EpisodeID), slog.String("file", m.To), slog.Any("err", backErr))
			return &MergeStrandedError{At: m.To, Err: upErr}
		}
		return fmt.Errorf("%w: %w", ErrMergeEntry, upErr)
	}
	m.item, m.fileMoved, m.pending = row, true, parent == ""
	if s.itemChanged != nil {
		s.itemChanged(row.ID)
	}
	s.scan.indexItem(ctx, row)
	slog.InfoContext(ctx, "library: episode merged into another entry of its series",
		slog.String("mediaItemID", m.EpisodeID), slog.String("from", m.From), slog.String("to", m.To))
	return nil
}

// moveFiles moves the video then its companions, and returns how to put
// them back. A companion that cannot move stays: the video is the episode.
// A move that fails, or is undone, leaves none of the folders it made.
func (w *mergeWork) moveFiles(ctx context.Context, m *plannedMove) (func() error, error) {
	src, relFrom, err := w.root(m.From)
	if err != nil {
		return nil, err
	}
	dst, relTo, err := w.root(m.To)
	if err != nil {
		return nil, err
	}
	fromDir, toDir := filepath.Dir(relFrom), filepath.Dir(relTo)
	made := missingFolders(dst, toDir)
	if err := moveRooted(ctx, src, relFrom, dst, relTo); err != nil {
		removeFolders(dst, made)
		return nil, err
	}
	var moved []companionMove
	for _, c := range m.companions {
		if cErr := moveRooted(ctx, src, filepath.Join(fromDir, c.from), dst, filepath.Join(toDir, c.to)); cErr != nil {
			slog.WarnContext(ctx, "library: companion file left in place",
				slog.String("file", filepath.Join(filepath.Dir(m.From), c.from)), slog.Any("err", cErr))
			continue
		}
		moved = append(moved, c)
	}
	return func() error {
		for _, c := range moved {
			if cErr := moveRooted(ctx, dst, filepath.Join(toDir, c.to), src, filepath.Join(fromDir, c.from)); cErr != nil {
				slog.WarnContext(ctx, "library: companion file not moved back",
					slog.String("file", filepath.Join(filepath.Dir(m.To), c.to)), slog.Any("err", cErr))
			}
		}
		if err := moveRooted(ctx, dst, relTo, src, relFrom); err != nil {
			return err
		}
		removeFolders(dst, made)
		return nil
	}, nil
}

// settleSeasons files the episodes that moved towards a season the target
// did not have. It runs once every move is known, so that it can tell a
// source season that came over whole from one that leaves an episode
// behind: the first joins the target as it is (the same row, with its
// title, artwork and overview), the second stays with the source for the
// episodes that stayed, and the target gets a season made as the scan makes
// one. An episode whose file did not move is never filed under the target.
func (s *CommandService) settleSeasons(ctx context.Context, w *mergeWork) {
	var order []string
	groups := map[string][]*plannedMove{}
	for i := range w.moves {
		m := &w.moves[i]
		if !m.fileMoved || !m.pending || m.season == nil {
			continue
		}
		id := string(m.season.ID)
		if groups[id] == nil {
			order = append(order, id)
		}
		groups[id] = append(groups[id], m)
	}
	for _, id := range order {
		group := groups[id]
		season := group[0].season
		if w.wholeSeasonMoved(season) {
			if err := s.adoptSeason(ctx, w, season); err == nil {
				continue
			} else {
				slog.WarnContext(ctx, "library: season could not join the target entry whole, its episodes are filed one by one",
					slog.String("mediaItemID", id), slog.Any("err", err))
			}
		}
		for _, m := range group {
			parent, err := s.targetSeason(ctx, w, m.Season)
			if err == nil {
				err = s.refile(ctx, m, parent)
			}
			if err != nil {
				m.err = fmt.Errorf("%w: %w", ErrMergeNotRefiled, err)
			}
		}
	}
}

// wholeSeasonMoved reports a source season that can join the target as it
// is: the target has no season of its number, every episode it holds either
// moved towards that number or has no file at all, and none stays behind.
func (w *mergeWork) wholeSeasonMoved(season *library.MediaItem) bool {
	num := indexOf(season)
	if w.targetSeasons[num] != nil {
		return false
	}
	byID := make(map[string]*plannedMove, len(w.moves))
	for i := range w.moves {
		byID[w.moves[i].EpisodeID] = &w.moves[i]
	}
	for _, c := range w.children[string(season.ID)] {
		m := byID[string(c.ID)]
		hasFile := c.File != nil && c.File.Path != ""
		switch {
		case m == nil:
			return false
		case m.fileMoved && m.err == nil && (!m.pending || m.Season == num):
		case !hasFile && m.State == MergeMoveNoFile, m.State == MergeMoveMissingFile:
		default:
			return false
		}
	}
	return true
}

// adoptSeason files a whole source season under the target, with the
// synthetic fingerprint a scan looks the target's season up by.
func (s *CommandService) adoptSeason(ctx context.Context, w *mergeWork, season *library.MediaItem) error {
	num := indexOf(season)
	row, err := s.mediaItems.GetByID(ctx, season.ID)
	if err != nil {
		return err
	}
	row.ParentID = string(w.target.ID)
	row.File = &library.MediaFile{Fingerprint: w.seasonFingerprint(num)}
	row.UpdatedAt = time.Now()
	if err := s.mediaItems.Update(ctx, row); err != nil {
		return err
	}
	if s.itemChanged != nil {
		s.itemChanged(row.ID)
	}
	w.targetSeasons[num] = row
	return nil
}

func (w *mergeWork) seasonFingerprint(num int) string {
	return fmt.Sprintf("season:%s:%s:%d", w.lib.ID, w.targetKey, num)
}

// targetSeason is the target's season of a number, made as the scan makes
// one when the target has none. Decided once per number.
func (s *CommandService) targetSeason(ctx context.Context, w *mergeWork, num int) (string, error) {
	if have := w.targetSeasons[num]; have != nil {
		return string(have.ID), nil
	}
	if err := w.seasonErrs[num]; err != nil {
		return "", err
	}
	created, err := library.NewMediaItem(w.lib.ID, library.Season, fmt.Sprintf("Season %d", num),
		library.WithMediaItemID(shared.MediaItemID(uuid.New().String())),
		library.WithMediaItemParent(string(w.target.ID)),
		library.WithMediaItemFile(&library.MediaFile{Fingerprint: w.seasonFingerprint(num)}),
		library.WithMediaItemIndexNumber(num),
	)
	if err == nil {
		err = s.mediaItems.Create(ctx, created)
	}
	if err != nil {
		w.seasonErrs[num] = fmt.Errorf("season of the target: %w", err)
		return "", w.seasonErrs[num]
	}
	// As a season the scan finds: the enricher fetches its poster and overview.
	if s.events != nil {
		evt := library.MediaItemAdded{MediaItemID: created.ID, LibraryID: w.lib.ID, Title: created.Title,
			SeriesTitle: w.target.Title, Type: created.Type, OccurredAt: time.Now()}
		if pErr := s.events.Publish(ctx, evt); pErr != nil {
			slog.WarnContext(ctx, "publish event", slog.String("event", evt.EventName()), slog.Any("err", pErr))
		}
	}
	w.targetSeasons[num] = created
	return string(created.ID), nil
}

// refile files a moved episode under its season of the target, on the row
// as it is now.
func (s *CommandService) refile(ctx context.Context, m *plannedMove, parentID string) error {
	row, err := s.mediaItems.GetByID(ctx, shared.MediaItemID(m.EpisodeID))
	if err != nil {
		return err
	}
	row.ParentID, row.UpdatedAt = parentID, time.Now()
	if err := s.mediaItems.Update(ctx, row); err != nil {
		return err
	}
	m.item, m.pending = row, false
	if s.itemChanged != nil {
		s.itemChanged(row.ID)
	}
	return nil
}

// dropEmptySource removes the source's seasons that hold nothing more, then
// the source itself if it holds nothing more, the way an admin delete does
// (search index, caches and events hear of it). It reads the rows again: the
// merge moved some. A row that still has anything filed under it is never
// deleted (the delete would take it all along), and the source entry stays
// whenever an episode failed: what was matched to it is still of use.
func (s *CommandService) dropEmptySource(ctx context.Context, w *mergeWork, failed bool) bool {
	all, err := s.mediaItems.ListByLibraryID(ctx, w.lib.ID)
	if err != nil {
		slog.WarnContext(ctx, "library: source entry not checked for removal after a merge",
			slog.String("mediaItemID", string(w.source.ID)), slog.Any("err", err))
		return false
	}
	children := map[string]int{}
	var seasons []*library.MediaItem
	for _, it := range all {
		if it == nil || it.ParentID == "" {
			continue
		}
		children[it.ParentID]++
		if it.ParentID == string(w.source.ID) && it.Type == library.Season {
			seasons = append(seasons, it)
		}
	}
	for _, season := range seasons {
		if children[string(season.ID)] > 0 {
			continue
		}
		if dErr := s.DeleteMediaItem(ctx, string(season.ID)); dErr != nil {
			slog.WarnContext(ctx, "library: empty season not removed after a merge",
				slog.String("mediaItemID", string(season.ID)), slog.Any("err", dErr))
			continue
		}
		children[string(w.source.ID)]--
	}
	if failed || children[string(w.source.ID)] > 0 {
		return false
	}
	if dErr := s.DeleteMediaItem(ctx, string(w.source.ID)); dErr != nil {
		slog.WarnContext(ctx, "library: empty series not removed after a merge",
			slog.String("mediaItemID", string(w.source.ID)), slog.Any("err", dErr))
		return false
	}
	return true
}

// removeEmptyFolders removes the folder a moved file left, then the ones
// above it up to its show's own folder, each only if empty. A library root
// is never removed, nor anything above the show's folder.
func (w *mergeWork) removeEmptyFolders(m *plannedMove) {
	if m.To == m.From {
		return
	}
	root, rel, err := w.root(m.From)
	if err != nil {
		return
	}
	base := libraryRootOf(w.lib.Paths, m.From)
	stop, err := filepath.Rel(base, m.showFolder)
	if err != nil {
		return
	}
	for d := filepath.Dir(rel); d != "." && !outside(d); d = filepath.Dir(d) {
		// Remove refuses a folder that still holds something.
		if root.Remove(d) != nil || d == stop {
			return
		}
	}
}
