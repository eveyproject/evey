package historyimport

// ingest.go - what the core does with the records a plugin sends during a
// preview: it matches them and keeps, per source user and (profile, item), the
// merged decision. It writes nothing; the preview is computed at the end of
// the run (preview.go).
//
// The decision rules, in order:
//   - a record of a source user that is not mapped writes nothing;
//   - not played and under a minute in: nothing worth keeping;
//   - at 90% of a known duration it counts as played;
//   - played: completed, at least one play, the position kept only for a
//     rewatch in progress (a minute in, not at the end);
//   - an unknown date is the Unix epoch, so it never wins over a local one.
//
// Matching, first by file: a source file whose path relative to its library
// root is an Evey file's (exact, else case-insensitive when it names one
// item), else whose file name and size are an Evey file's (one item). A file
// match wins over the ids: the history goes to the file's item, an episode
// needs no numbers, and ids that disagree with the item's are only counted.
// Without a file match, movie: its ids on the movies, else its normalized
// title and year. Episode: the show by its ids, else by its title and year,
// then the episode by its numbers under that show; failing that, the episode
// by its own ids. Every matching item takes the record: the same film in two
// libraries gets both.

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/eveyproject/evey/internal/pkg/titlematch"
)

const (
	// minPositionMs is the noise floor: a minute in is a start, not a view.
	minPositionMs = 60_000
	// maxEpisodeSpan caps a multi-episode file's range.
	maxEpisodeSpan = 10
	// maxUnmatchedKept is how many unmatched records the report lists.
	maxUnmatchedKept = 200
	// maxSkippedUsersKept bounds the skipped users list against a plugin
	// sending a new source id on every record.
	maxSkippedUsersKept = 200
	// maxUnmatchedPerUser is how many unmatched records a preview user lists.
	maxUnmatchedPerUser = 200
	// maxDivergentPerUser is how many divergent file matches a preview user
	// lists.
	maxDivergentPerUser = 200
	// maxPlaylistsPerUser bounds a source user's playlists, maxPlaylistName
	// a playlist's name.
	maxPlaylistsPerUser = 200
	maxPlaylistName     = 255
)

// How a record was matched.
const (
	matchFile  = "file"
	matchIDs   = "ids"
	matchTitle = "title"
)

// Provider keys of the core.
const (
	keyTMDB = "tmdb"
	keyIMDB = "imdb"
	keyTVDB = "thetvdb"
)

const (
	typeMovie   = "movie"
	typeSeries  = "series"
	typeEpisode = "episode"
)

// epoch is the date of a record whose source does not know it.
var epoch = time.Unix(0, 0).UTC()

// matchCache is what a run learnt of the libraries: a library import is tens
// of thousands of records over the same few thousand shows and films.
type matchCache struct {
	ids          map[string]map[ProviderID][]string // item type -> probe -> ids (empty: known miss)
	titlesLoaded bool
	titles       map[string][]TitleEntry // normalized title or original title -> items
	shows        map[string]showHit      // show key -> series
	episodes     map[string]*seriesEpisodes
	filesLoaded  bool
	byRel        map[string][]*fileRef   // normalized relative path -> files
	byRelFold    map[string][]*fileRef   // the same, lower-cased
	byNameSize   map[nameSize][]*fileRef // file name and size -> files
}

// showHit is the series of a show key, and whether the title found them.
type showHit struct {
	series  []string
	byTitle bool
}

// fileRef is an Evey file of the index, its ids cleaned.
type fileRef struct {
	item    string
	ids     []ProviderID
	showIDs []ProviderID
}

type nameSize struct {
	name string
	size int64
}

type seriesEpisodes struct {
	byNumber map[[2]int][]string // (season, episode) -> episode ids
	direct   map[int][]string    // episode number -> ids, episodes without a season row
}

func newMatchCache() *matchCache {
	return &matchCache{
		ids:      map[string]map[ProviderID][]string{typeMovie: {}, typeSeries: {}, typeEpisode: {}},
		titles:   map[string][]TitleEntry{},
		shows:    map[string]showHit{},
		episodes: map[string]*seriesEpisodes{},
	}
}

// prepared is a record cleaned up for matching.
type prepared struct {
	rec      Record
	entry    MappingEntry
	ids      []ProviderID
	showIDs  []ProviderID
	decision decision
	// watch is false for a record that only carries a favorite or a rating.
	watch bool
}

type decision struct {
	completed  bool
	positionMs int64
	playCount  int
	lastPlayed time.Time
}

// decide applies the rules on what a record is worth; ok is false when it is
// worth nothing.
func decide(r Record, now time.Time) (decision, bool) {
	pos := max(r.PositionMs, 0)
	nearEnd := r.DurationMs > 0 && pos*10 >= r.DurationMs*9
	played := r.Played || nearEnd
	if !played && pos < minPositionMs {
		return decision{}, false
	}
	d := decision{lastPlayed: r.LastPlayedAt}
	if d.lastPlayed.IsZero() || d.lastPlayed.Before(epoch) {
		d.lastPlayed = epoch
	}
	if d.lastPlayed.After(now) {
		// A date in the future would hold the row against every local play.
		d.lastPlayed = now
	}
	// The database keeps microseconds: a finer date would always look newer
	// than the row it was written to, and a second import would not be a
	// no-op.
	d.lastPlayed = d.lastPlayed.Truncate(time.Microsecond)
	if played {
		d.completed = true
		d.playCount = max(1, r.PlayCount)
		if pos >= minPositionMs && !nearEnd {
			d.positionMs = pos
		}
		return d, true
	}
	d.playCount = max(0, r.PlayCount)
	d.positionMs = pos
	return d, true
}

// Ingest takes a batch of records the plugin sent during its preview run.
func (s *Service) Ingest(ctx context.Context, pluginID, sourceID string, records []Record) (Counts, error) {
	return s.IngestBatch(ctx, pluginID, sourceID, records, nil)
}

// IngestBatch takes a batch the plugin sent during its preview run: records
// and playlists. sourceID must be the running preview's source: a plugin
// with several servers never mixes one's records into another's preview.
func (s *Service) IngestBatch(ctx context.Context, pluginID, sourceID string, records []Record, playlists []Playlist) (Counts, error) {
	if len(records) > MaxRecordsPerCall || len(playlists) > MaxPlaylistsPerCall {
		return Counts{}, ErrTooManyRecords
	}
	for _, r := range records {
		if r.Kind != KindMovie && r.Kind != KindEpisode {
			return Counts{}, fmt.Errorf("%w: %q", ErrUnknownKind, r.Kind)
		}
	}
	for _, pl := range playlists {
		if len(pl.Items) > MaxPlaylistItems {
			return Counts{}, ErrTooManyRecords
		}
		for _, r := range pl.Items {
			if r.Kind != KindMovie && r.Kind != KindEpisode {
				return Counts{}, fmt.Errorf("%w: %q", ErrUnknownKind, r.Kind)
			}
		}
	}
	s.mu.Lock()
	rn := s.runs[pluginID]
	forgotten := rn != nil && rn.forgotten
	s.mu.Unlock()
	if rn == nil || forgotten {
		return Counts{}, ErrNoImportRunning
	}
	if strings.TrimSpace(sourceID) != rn.src.id {
		return Counts{}, ErrSourceMismatch
	}
	// One batch at a time per run: the cache and the staged rows are the
	// run's.
	rn.ingestMu.Lock()
	defer rn.ingestMu.Unlock()
	s.mu.Lock()
	closed := rn.closed
	s.mu.Unlock()
	if closed {
		// The run is computing its preview: a late batch would not be in it.
		return Counts{}, ErrNoImportRunning
	}

	counts := Counts{Received: len(records)}
	now := s.now().UTC()
	var work []*prepared
	skipped := map[string]int{}
	for _, r := range records {
		entry, mapped := rn.byUser[r.SourceUserID]
		if !mapped {
			counts.SkippedUser++
			skipped[r.SourceUserID]++
			continue
		}
		acc := rn.user(entry.SourceUserID)
		acc.received++
		d, ok := decide(r, now)
		marked := r.Favorite || r.Rating != 0
		if !ok && !marked {
			counts.Ignored++
			acc.ignored++
			continue
		}
		p := &prepared{rec: r, entry: entry, decision: d, watch: ok}
		own := cleanIDs(r.IDs)
		if r.Kind == KindEpisode {
			p.showIDs = cleanIDs(r.ShowIDs)
			own = withoutIDs(own, p.showIDs)
		}
		p.ids = own
		work = append(work, p)
	}

	matches, err := s.match(ctx, rn.cache, work)
	if err != nil {
		return Counts{}, err
	}
	var unmatched []UnmatchedItem
	for i, p := range work {
		acc := rn.user(p.entry.SourceUserID)
		items := matches[i].items
		if len(items) == 0 {
			counts.Unmatched++
			acc.unmatched++
			u := UnmatchedItem{
				SourceUserName: p.entry.SourceUserName, Kind: p.rec.Kind, Title: p.rec.Title,
				Year: p.rec.Year, Season: p.rec.Season, Episode: p.rec.Episode,
			}
			unmatched = append(unmatched, u)
			if len(acc.unmatchedItems) < maxUnmatchedPerUser {
				acc.unmatchedItems = append(acc.unmatchedItems, u)
			} else {
				acc.unmatchedTruncated = true
			}
			continue
		}
		counts.Imported++
		acc.matched++
		acc.countMatch(p, matches[i])
		st := WatchState{
			Completed:    p.decision.completed,
			PositionMs:   p.decision.positionMs,
			PlayCount:    p.decision.playCount,
			LastPlayedAt: p.decision.lastPlayed,
		}
		m := mark{favorite: p.rec.Favorite, rating: foldRating(p.rec.Rating)}
		for _, item := range items {
			k := StateKey{ProfileID: p.entry.ProfileID, MediaItemID: item}
			if p.watch {
				acc.stage(k, st)
			}
			if m.favorite || m.rating != 0 {
				acc.stageMark(k, m)
			}
		}
	}
	if err := s.ingestPlaylists(ctx, rn, playlists); err != nil {
		return Counts{}, err
	}
	s.recordBatch(rn, counts, unmatched, skipped)
	return counts, nil
}

// ingestPlaylists matches the items of the playlists of mapped source users
// and keeps them per source user, in order. A playlist sent over several
// calls (same id) is one; a source user's playlists and a playlist's items
// are bounded.
func (s *Service) ingestPlaylists(ctx context.Context, rn *run, playlists []Playlist) error {
	var work []*prepared
	type slot struct {
		acc *userAcc
		pl  *playlistAcc
	}
	var slots []slot
	for _, pl := range playlists {
		entry, mapped := rn.byUser[pl.SourceUserID]
		name := strings.TrimSpace(pl.Name)
		if !mapped || name == "" {
			continue
		}
		acc := rn.user(entry.SourceUserID)
		key := strings.TrimSpace(pl.ID)
		if key == "" {
			key = "name:" + name
		}
		pa := acc.playlists[key]
		if pa == nil {
			if len(acc.playlistOrder) >= maxPlaylistsPerUser {
				continue
			}
			pa = &playlistAcc{name: truncate(name, maxPlaylistName)}
			acc.playlists[key] = pa
			acc.playlistOrder = append(acc.playlistOrder, key)
		}
		for _, r := range pl.Items {
			if pa.total >= MaxPlaylistItems {
				break
			}
			pa.total++
			p := &prepared{rec: r, entry: entry}
			own := cleanIDs(r.IDs)
			if r.Kind == KindEpisode {
				p.showIDs = cleanIDs(r.ShowIDs)
				own = withoutIDs(own, p.showIDs)
			}
			p.ids = own
			work = append(work, p)
			slots = append(slots, slot{acc: acc, pl: pa})
		}
	}
	if len(work) == 0 {
		return nil
	}
	matches, err := s.match(ctx, rn.cache, work)
	if err != nil {
		return err
	}
	for i := range work {
		pa := slots[i].pl
		if len(matches[i].items) == 0 {
			continue
		}
		pa.matched++
		for _, item := range matches[i].items {
			if !contains(pa.items, item) {
				pa.items = append(pa.items, item)
			}
		}
	}
	return nil
}

// foldRating keeps the sign of a plugin's rating: Evey stores 1, -1 or 0.
func foldRating(r int) int {
	switch {
	case r > 0:
		return 1
	case r < 0:
		return -1
	}
	return 0
}

// userAcc is what a run gathered for one mapped source user.
type userAcc struct {
	received, matched, unmatched, ignored int
	unmatchedItems                        []UnmatchedItem
	unmatchedTruncated                    bool
	byFile, byIDs, byTitle, divergent     int
	divergentItems                        []DivergentItem
	divergentTruncated                    bool
	// rows is the merged import decision per (profile, item), in the order
	// first met.
	rows  map[StateKey]WatchState
	order []StateKey
	// marks is the favorite and rating per (profile, item), in the order
	// first met.
	marks     map[StateKey]mark
	markOrder []StateKey
	// playlists is the source user's playlists by source id, in the order
	// first met.
	playlists     map[string]*playlistAcc
	playlistOrder []string
}

// mark is a user's favorite and rating on an item.
type mark struct {
	favorite bool
	rating   int
}

// playlistAcc is a source playlist as matched: its items in Evey, in the
// source's order, each once.
type playlistAcc struct {
	name           string
	total, matched int
	items          []string
}

func (rn *run) user(sourceUserID string) *userAcc {
	acc := rn.users[sourceUserID]
	if acc == nil {
		acc = &userAcc{rows: map[StateKey]WatchState{}, marks: map[StateKey]mark{}, playlists: map[string]*playlistAcc{}}
		rn.users[sourceUserID] = acc
	}
	return acc
}

// stageMark merges a mark: a favorite anywhere is one, the first opinion
// met stands.
func (a *userAcc) stageMark(k StateKey, m mark) {
	prev, seen := a.marks[k]
	if !seen {
		a.marks[k] = m
		a.markOrder = append(a.markOrder, k)
		return
	}
	prev.favorite = prev.favorite || m.favorite
	if prev.rating == 0 {
		prev.rating = m.rating
	}
	a.marks[k] = prev
}

// countMatch counts how a matched record was matched, and lists the file
// matches whose ids disagree with the item's.
func (a *userAcc) countMatch(p *prepared, m matchResult) {
	switch m.how {
	case matchFile:
		a.byFile++
	case matchTitle:
		a.byTitle++
	default:
		a.byIDs++
	}
	// Counted per Evey item, as listed: one record whose two files matched
	// two items diverges twice.
	a.divergent += len(m.divergent)
	for _, d := range m.divergent {
		if len(a.divergentItems) >= maxDivergentPerUser {
			a.divergentTruncated = true
			return
		}
		a.divergentItems = append(a.divergentItems, DivergentItem{
			MediaItemID: d.item, SourceTitle: p.rec.Title, SourceIDs: d.source, EveyIDs: d.evey,
		})
	}
}

func (a *userAcc) stage(k StateKey, st WatchState) {
	prev, seen := a.rows[k]
	if !seen {
		a.rows[k] = st
		a.order = append(a.order, k)
		return
	}
	a.rows[k] = mergeState(prev, st)
}

// matchResult is the items of a record and how they were found.
type matchResult struct {
	items     []string
	how       string
	divergent []divergence
}

// divergence is a file matched item whose ids disagree with the record's:
// the disagreeing keys ("show." prefixed for a series id) and their values.
type divergence struct {
	item         string
	source, evey map[string]string
}

// match resolves every prepared record to its media item ids, in the order
// given: by its files first, then by ids and titles. The id probes are
// batched: one query per item type for the whole batch, and none for a probe
// the run already asked, nor for a record its files matched.
func (s *Service) match(ctx context.Context, c *matchCache, work []*prepared) ([]matchResult, error) {
	out := make([]matchResult, len(work))
	for i, p := range work {
		if len(p.rec.Files) == 0 {
			continue
		}
		if err := s.loadFiles(ctx, c); err != nil {
			return nil, err
		}
		refs := c.byFiles(p.rec.Files)
		if len(refs) == 0 {
			continue
		}
		m := matchResult{how: matchFile}
		for _, ref := range refs {
			m.items = append(m.items, ref.item)
			if d, ok := diverges(p, ref); ok {
				m.divergent = append(m.divergent, d)
			}
		}
		out[i] = m
	}
	byFile := func(i int) bool { return out[i].how == matchFile }

	var moviePr, seriesPr []ProviderID
	for i, p := range work {
		switch {
		case byFile(i):
		case p.rec.Kind == KindMovie:
			moviePr = append(moviePr, p.ids...)
		default:
			seriesPr = append(seriesPr, p.showIDs...)
		}
	}
	if err := s.prefetchIDs(ctx, c, typeMovie, moviePr); err != nil {
		return nil, err
	}
	if err := s.prefetchIDs(ctx, c, typeSeries, seriesPr); err != nil {
		return nil, err
	}

	shows := make([]showHit, len(work))
	var newSeries []string
	for i, p := range work {
		if byFile(i) {
			continue
		}
		if p.rec.Kind == KindMovie {
			if items := c.lookup(typeMovie, p.ids); len(items) > 0 {
				out[i] = matchResult{items: items, how: matchIDs}
				continue
			}
			titled, err := s.moviesByTitle(ctx, c, p.rec)
			if err != nil {
				return nil, err
			}
			out[i] = matchResult{items: titled, how: matchTitle}
			continue
		}
		hit, err := s.showsOf(ctx, c, p)
		if err != nil {
			return nil, err
		}
		shows[i] = hit
		for _, sid := range hit.series {
			if _, ok := c.episodes[sid]; !ok && !contains(newSeries, sid) {
				newSeries = append(newSeries, sid)
			}
		}
	}
	if err := s.prefetchEpisodes(ctx, c, newSeries); err != nil {
		return nil, err
	}

	var episodePr []ProviderID
	for i, p := range work {
		if p.rec.Kind != KindEpisode || byFile(i) {
			continue
		}
		how := matchIDs
		if shows[i].byTitle {
			how = matchTitle
		}
		out[i] = matchResult{items: c.episodesByNumber(shows[i].series, p.rec), how: how}
		if len(out[i].items) == 0 {
			episodePr = append(episodePr, p.ids...)
		}
	}
	if err := s.prefetchIDs(ctx, c, typeEpisode, episodePr); err != nil {
		return nil, err
	}
	for i, p := range work {
		if p.rec.Kind == KindEpisode && !byFile(i) && len(out[i].items) == 0 {
			out[i] = matchResult{items: c.lookup(typeEpisode, p.ids), how: matchIDs}
		}
	}
	return out, nil
}

// loadFiles reads the file index once per run, on the first record that
// carries files.
func (s *Service) loadFiles(ctx context.Context, c *matchCache) error {
	if c.filesLoaded {
		return nil
	}
	entries, err := s.matcher.FileIndex(ctx)
	if err != nil {
		return fmt.Errorf("historyimport: file index: %w", err)
	}
	c.byRel = map[string][]*fileRef{}
	c.byRelFold = map[string][]*fileRef{}
	c.byNameSize = map[nameSize][]*fileRef{}
	for _, e := range entries {
		ref := &fileRef{item: e.MediaItemID, ids: cleanIDs(e.IDs), showIDs: cleanIDs(e.ShowIDs)}
		rel := normalizePath(e.RelativePath)
		if rel != "" {
			c.byRel[rel] = append(c.byRel[rel], ref)
			c.byRelFold[strings.ToLower(rel)] = append(c.byRelFold[strings.ToLower(rel)], ref)
		}
		name := rel
		if name == "" {
			name = normalizePath(e.Path)
		}
		if name != "" && e.Size > 0 {
			k := nameSize{name: path.Base(name), size: e.Size}
			c.byNameSize[k] = append(c.byNameSize[k], ref)
		}
	}
	c.filesLoaded = true
	return nil
}

// byFiles is the Evey files of the record's files, each item once. A file
// matches by its relative path (exact, every file holding it; else
// case-insensitive, one item only), else by its file name and size (one item
// only: two items sharing a name and a size are not told apart).
func (c *matchCache) byFiles(files []SourceFile) []*fileRef {
	var out []*fileRef
	seen := map[string]bool{}
	add := func(refs []*fileRef) {
		for _, r := range refs {
			if !seen[r.item] {
				seen[r.item] = true
				out = append(out, r)
			}
		}
	}
	for _, f := range files {
		rel := normalizePath(f.RelativePath)
		if rel != "" {
			if refs := c.byRel[rel]; len(refs) > 0 {
				add(refs)
				continue
			}
			if refs := c.byRelFold[strings.ToLower(rel)]; oneItem(refs) {
				add(refs)
				continue
			}
		}
		if f.Size <= 0 {
			continue
		}
		name := rel
		if name == "" {
			name = normalizePath(f.Path)
		}
		if name == "" {
			continue
		}
		if refs := c.byNameSize[nameSize{name: path.Base(name), size: f.Size}]; oneItem(refs) {
			add(refs)
		}
	}
	return out
}

// oneItem reports whether the files are all of one item.
func oneItem(refs []*fileRef) bool {
	if len(refs) == 0 {
		return false
	}
	for _, r := range refs[1:] {
		if r.item != refs[0].item {
			return false
		}
	}
	return true
}

// diverges compares the record's ids with those of the item its file
// matched, on the providers both know: the episode's own ids, and the show's
// against the item's series.
func diverges(p *prepared, ref *fileRef) (divergence, bool) {
	d := divergence{item: ref.item, source: map[string]string{}, evey: map[string]string{}}
	compare := func(prefix string, rec, item []ProviderID) {
		for _, r := range rec {
			var values []string
			for _, e := range item {
				if e.Key == r.Key {
					values = append(values, e.Value)
				}
			}
			if len(values) > 0 && !contains(values, r.Value) {
				d.source[prefix+r.Key] = r.Value
				d.evey[prefix+r.Key] = values[0]
			}
		}
	}
	compare("", p.ids, ref.ids)
	compare("show.", p.showIDs, ref.showIDs)
	return d, len(d.source) > 0
}

// normalizePath is a path in one form for comparing: "/" separated, cleaned,
// Unicode NFC, without a leading "/". "" for an empty path.
func normalizePath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	if p == "" {
		return ""
	}
	p = strings.TrimPrefix(path.Clean("/"+norm.NFC.String(p)), "/")
	return p
}

// RelativeToRoot is the path of a file relative to the deepest of the roots
// that contains it, "/" separated; "" when none does.
func RelativeToRoot(file string, roots []string) string {
	f := path.Clean("/" + file)
	best, bestLen := "", -1
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		r := path.Clean("/" + root)
		prefix := strings.TrimSuffix(r, "/") + "/"
		if !strings.HasPrefix(f, prefix) || len(r) <= bestLen {
			continue
		}
		best, bestLen = f[len(prefix):], len(r)
	}
	return best
}

// prefetchIDs asks the libraries about the probes the run has not asked yet.
func (s *Service) prefetchIDs(ctx context.Context, c *matchCache, itemType string, probes []ProviderID) error {
	known := c.ids[itemType]
	var ask []ProviderID
	for _, pr := range probes {
		if _, ok := known[pr]; ok || containsProbe(ask, pr) {
			continue
		}
		ask = append(ask, pr)
	}
	if len(ask) == 0 {
		return nil
	}
	found, err := s.matcher.FindByProviderIDs(ctx, itemType, ask)
	if err != nil {
		return fmt.Errorf("historyimport: find %s by ids: %w", itemType, err)
	}
	for _, pr := range ask {
		known[pr] = found[pr]
		if known[pr] == nil {
			known[pr] = []string{}
		}
	}
	return nil
}

// lookup is every cached item carrying one of the ids.
func (c *matchCache) lookup(itemType string, ids []ProviderID) []string {
	var out []string
	for _, pr := range ids {
		for _, item := range c.ids[itemType][pr] {
			if !contains(out, item) {
				out = append(out, item)
			}
		}
	}
	return out
}

// loadTitles reads the title index once per run, on the first record that
// needs it: a fallback must not scan the table per record.
func (s *Service) loadTitles(ctx context.Context, c *matchCache) error {
	if c.titlesLoaded {
		return nil
	}
	entries, err := s.matcher.TitleIndex(ctx)
	if err != nil {
		return fmt.Errorf("historyimport: title index: %w", err)
	}
	for _, e := range entries {
		var keys []string
		for _, t := range []string{e.Title, e.OriginalTitle, e.ScanTitle} {
			if n := titlematch.Normalize(t); n != "" && !contains(keys, n) {
				keys = append(keys, n)
			}
		}
		for _, k := range keys {
			c.titles[k] = append(c.titles[k], e)
		}
	}
	c.titlesLoaded = true
	return nil
}

// byTitle lists the items of itemType whose title or original title is one
// of the record's, each once.
func (c *matchCache) byTitle(itemType string, r Record) []TitleEntry {
	var out []TitleEntry
	seen := map[string]bool{}
	for _, t := range []string{r.Title, r.OriginalTitle} {
		n := titlematch.Normalize(t)
		if n == "" {
			continue
		}
		for _, e := range c.titles[n] {
			if e.Type == itemType && !seen[e.ID] {
				seen[e.ID] = true
				out = append(out, e)
			}
		}
	}
	return out
}

// moviesByTitle is the movie fallback: same title, same year. A movie
// without a year is not matched by title, a remake shares its title.
func (s *Service) moviesByTitle(ctx context.Context, c *matchCache, r Record) ([]string, error) {
	if r.Year <= 0 || (r.Title == "" && r.OriginalTitle == "") {
		return nil, nil
	}
	if err := s.loadTitles(ctx, c); err != nil {
		return nil, err
	}
	var out []string
	for _, e := range c.byTitle(typeMovie, r) {
		if e.Year == r.Year {
			out = append(out, e.ID)
		}
	}
	return out, nil
}

// showsOf finds the series of an episode record: by the show's ids, else by
// its title and year.
func (s *Service) showsOf(ctx context.Context, c *matchCache, p *prepared) (showHit, error) {
	key := showKey(p)
	if hit, ok := c.shows[key]; ok {
		return hit, nil
	}
	hit := showHit{series: c.lookup(typeSeries, p.showIDs)}
	if len(hit.series) == 0 && (p.rec.Title != "" || p.rec.OriginalTitle != "") {
		if err := s.loadTitles(ctx, c); err != nil {
			return showHit{}, err
		}
		hit = showHit{series: seriesByTitle(c.byTitle(typeSeries, p.rec), p.rec.Year), byTitle: true}
	}
	c.shows[key] = hit
	return hit, nil
}

// seriesByTitle keeps the candidates of the record's year. Without a year
// they must all be one show (the same year: one show in several libraries),
// two shows of the same name are not told apart by guessing.
func seriesByTitle(candidates []TitleEntry, year int) []string {
	var out []string
	if year > 0 {
		for _, e := range candidates {
			if e.Year == year {
				out = append(out, e.ID)
			}
		}
		return out
	}
	for _, e := range candidates {
		if e.Year != candidates[0].Year {
			return nil
		}
		out = append(out, e.ID)
	}
	return out
}

// showKey identifies a show across the records of a run.
func showKey(p *prepared) string {
	var b strings.Builder
	for _, pr := range p.showIDs {
		b.WriteString(pr.Key + "=" + pr.Value + ";")
	}
	b.WriteString("|" + titlematch.Normalize(p.rec.Title) + "|" + titlematch.Normalize(p.rec.OriginalTitle) + "|" + strconv.Itoa(p.rec.Year))
	return b.String()
}

// prefetchEpisodes reads the episodes of the series the run meets for the
// first time.
func (s *Service) prefetchEpisodes(ctx context.Context, c *matchCache, seriesIDs []string) error {
	if len(seriesIDs) == 0 {
		return nil
	}
	refs, err := s.matcher.EpisodesOf(ctx, seriesIDs)
	if err != nil {
		return fmt.Errorf("historyimport: episodes of series: %w", err)
	}
	for _, sid := range seriesIDs {
		c.episodes[sid] = &seriesEpisodes{byNumber: map[[2]int][]string{}, direct: map[int][]string{}}
	}
	for _, e := range refs {
		se := c.episodes[e.SeriesID]
		if se == nil {
			continue
		}
		if e.Direct {
			se.direct[e.Episode] = append(se.direct[e.Episode], e.ID)
		} else {
			k := [2]int{e.Season, e.Episode}
			se.byNumber[k] = append(se.byNumber[k], e.ID)
		}
	}
	return nil
}

// episodesByNumber finds the record's episodes (its whole range) under the
// series. An episode without a season row is taken for season 1: a show
// without season folders.
func (c *matchCache) episodesByNumber(series []string, r Record) []string {
	if r.Season < 0 || r.Episode < 1 {
		return nil
	}
	last := r.Episode
	if r.EpisodeEnd > last {
		last = min(r.EpisodeEnd, r.Episode+maxEpisodeSpan-1)
	}
	var out []string
	for _, sid := range series {
		se := c.episodes[sid]
		if se == nil {
			continue
		}
		for n := r.Episode; n <= last; n++ {
			ids := se.byNumber[[2]int{r.Season, n}]
			if len(ids) == 0 && r.Season == 1 {
				ids = se.direct[n]
			}
			for _, item := range ids {
				if !contains(out, item) {
					out = append(out, item)
				}
			}
		}
	}
	return out
}

// cleanIDs keeps the provider ids the core knows, in its own keys and forms,
// and drops the placeholders sources write for "none".
func cleanIDs(in map[string]string) []ProviderID {
	var out []ProviderID
	add := func(key, value string) {
		if value == "" {
			return
		}
		pr := ProviderID{Key: key, Value: value}
		if !containsProbe(out, pr) {
			out = append(out, pr)
		}
	}
	for k, v := range in {
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "tmdb":
			add(keyTMDB, numericID(v))
		case "tvdb", "thetvdb":
			add(keyTVDB, numericID(v))
		case "imdb":
			add(keyIMDB, imdbID(v))
		}
	}
	// Map iteration order is random; the show key must not be.
	slices.SortFunc(out, func(a, b ProviderID) int {
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return strings.Compare(a.Value, b.Value)
	})
	return out
}

// numericID is a positive integer id in its canonical form, "" otherwise.
func numericID(v string) string {
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

// imdbID is "tt" and at least seven digits, the form the core stores.
func imdbID(v string) string {
	v = strings.ToLower(v)
	digits := strings.TrimPrefix(v, "tt")
	if digits == "" || len(digits) > 12 {
		return ""
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return fmt.Sprintf("tt%07d", n)
}

// withoutIDs drops from own the ids the show also carries: a source that
// copies the show's ids onto its episodes would match every episode to one.
func withoutIDs(own, show []ProviderID) []ProviderID {
	out := own[:0:0]
	for _, pr := range own {
		if !containsProbe(show, pr) {
			out = append(out, pr)
		}
	}
	return out
}

func containsProbe(list []ProviderID, pr ProviderID) bool { return slices.Contains(list, pr) }

func contains(list []string, v string) bool { return slices.Contains(list, v) }
