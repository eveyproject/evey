package historyimport

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
)

// --- fakes ---

type fakePlugins struct{ m map[string]*plugin.Plugin }

func (f *fakePlugins) GetByID(_ context.Context, id string) (*plugin.Plugin, error) {
	if p, ok := f.m[id]; ok {
		cp := *p
		return &cp, nil
	}
	return nil, shared.ErrNotFound
}

type fakeAsker struct {
	fn    func(ctx context.Context, pluginID, event string, payload map[string]any) (map[string]any, bool, error)
	typed func(ctx context.Context, pluginID, event string, payload map[string]any) (plugin.Answer, error)
	// users, when set, answers UsersEvent with the typed history_users.
	users []plugin.HistoryUser
}

// Ask answers in JSON (result_json) unless typed is set.
func (f *fakeAsker) Ask(ctx context.Context, pluginID, event string, payload map[string]any, _ time.Duration) (plugin.Answer, error) {
	if event == UsersEvent && f.users != nil {
		return plugin.Answer{Handled: true, HistoryUsers: &plugin.HistoryUsersAnswer{Users: f.users}}, nil
	}
	if f.typed != nil {
		return f.typed(ctx, pluginID, event, payload)
	}
	m, handled, err := f.fn(ctx, pluginID, event, payload)
	return plugin.Answer{Handled: handled, JSON: m}, err
}

type fakeUsers struct{ m map[shared.UserID]bool }

func (f *fakeUsers) GetByID(_ context.Context, id shared.UserID) (*user.User, error) {
	if f.m[id] {
		return &user.User{ID: id, Username: string(id)}, nil
	}
	return nil, shared.ErrNotFound
}

type fakeProfiles struct {
	m map[shared.ProfileID]shared.UserID
}

func (f *fakeProfiles) GetByID(_ context.Context, id shared.ProfileID) (*user.Profile, error) {
	if u, ok := f.m[id]; ok {
		return &user.Profile{ID: id, UserID: u, Name: "Profile " + string(id)}, nil
	}
	return nil, shared.ErrNotFound
}

type fakeStore struct {
	mu      sync.Mutex
	mapping map[string][]MappingEntry
	reports map[string]Report
}

// fakeStore keys its rows by "plugin/source".
func (f *fakeStore) ListMapping(_ context.Context, pluginID, sourceID string) ([]MappingEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]MappingEntry(nil), f.mapping[pluginID+"/"+sourceID]...), nil
}

func (f *fakeStore) ReplaceMapping(_ context.Context, pluginID, sourceID string, entries []MappingEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mapping[pluginID+"/"+sourceID] = append([]MappingEntry(nil), entries...)
	return nil
}

func (f *fakeStore) SaveReport(_ context.Context, pluginID, sourceID string, r Report) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports[pluginID+"/"+sourceID] = r
	return nil
}

// waitReport waits for the run's report: the run is marked finished just
// before the report is stored.
func waitReport(t *testing.T, f *fakeStore) Report {
	t.Helper()
	var rep *Report
	require.Eventually(t, func() bool {
		rep, _ = f.GetReport(context.Background(), testPlugin, testSource)
		return rep != nil
	}, 2*time.Second, 5*time.Millisecond, "the report is stored")
	return *rep
}

func (f *fakeStore) GetReport(_ context.Context, pluginID, sourceID string) (*Report, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.reports[pluginID+"/"+sourceID]; ok {
		return &r, nil
	}
	return nil, nil
}

// fakeMatcher holds items by provider id, the title index and episodes.
type fakeMatcher struct {
	byID     map[string]map[ProviderID][]string
	titles   []TitleEntry
	episodes []EpisodeRef
	names    map[string]ItemTitle
	files    []FileEntry
	idCalls  int
	titleIdx int
	fileIdx  int
}

func (f *fakeMatcher) FindByProviderIDs(_ context.Context, itemType string, probes []ProviderID) (map[ProviderID][]string, error) {
	f.idCalls++
	out := map[ProviderID][]string{}
	for _, p := range probes {
		if ids := f.byID[itemType][p]; len(ids) > 0 {
			out[p] = ids
		}
	}
	return out, nil
}

func (f *fakeMatcher) TitleIndex(context.Context) ([]TitleEntry, error) {
	f.titleIdx++
	return f.titles, nil
}

func (f *fakeMatcher) ItemTitles(_ context.Context, ids []string) (map[string]ItemTitle, error) {
	out := map[string]ItemTitle{}
	for _, id := range ids {
		if t, ok := f.names[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}

func (f *fakeMatcher) EpisodesOf(_ context.Context, seriesIDs []string) ([]EpisodeRef, error) {
	var out []EpisodeRef
	for _, e := range f.episodes {
		if contains(seriesIDs, e.SeriesID) {
			out = append(out, e)
		}
	}
	return out, nil
}

// fakeStates is the Evey watch states; it records every write.
type fakeStates struct {
	mu      sync.Mutex
	rows    map[StateKey]WatchState
	writes  int
	locked  int
	updates []StateRow
	inserts []StateRow
	// beforeLock runs when the apply reads the rows to lock: another writer
	// getting there first.
	beforeLock func()
}

func (f *fakeStates) ReadStates(_ context.Context, keys []StateKey, forUpdate bool) (map[StateKey]WatchState, error) {
	if forUpdate && f.beforeLock != nil {
		f.beforeLock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if forUpdate {
		f.locked++
	}
	out := map[StateKey]WatchState{}
	for _, k := range keys {
		if st, ok := f.rows[k]; ok {
			out[k] = st
		}
	}
	return out, nil
}

func (f *fakeStates) WriteStates(_ context.Context, updates, inserts []StateRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	for _, r := range inserts {
		if _, ok := f.rows[r.Key]; ok {
			return ErrPreviewStale
		}
	}
	for _, r := range append(slices.Clone(updates), inserts...) {
		st := r.State
		st.Exists = true
		f.rows[r.Key] = st
	}
	f.updates = append(f.updates, updates...)
	f.inserts = append(f.inserts, inserts...)
	return nil
}

func (f *fakeStates) set(profile shared.ProfileID, item string, st WatchState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st.Exists = true
	f.rows[StateKey{ProfileID: profile, MediaItemID: item}] = st
}

func (f *fakeStates) get(profile shared.ProfileID, item string) WatchState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rows[StateKey{ProfileID: profile, MediaItemID: item}]
}

type harness struct {
	svc     *Service
	store   *fakeStore
	matcher *fakeMatcher
	states  *fakeStates
	asker   *fakeAsker
	plugins *fakePlugins
	clockMu sync.Mutex
	clock   time.Time
}

func (h *harness) advance(d time.Duration) {
	h.clockMu.Lock()
	h.clock = h.clock.Add(d)
	h.clockMu.Unlock()
}

const (
	testPlugin = "plg-import"
	testSource = "src-a"
)

var testNow = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		store: &fakeStore{mapping: map[string][]MappingEntry{}, reports: map[string]Report{}},
		matcher: &fakeMatcher{byID: map[string]map[ProviderID][]string{
			typeMovie: {}, typeSeries: {}, typeEpisode: {},
		}},
		states: &fakeStates{rows: map[StateKey]WatchState{}},
		asker: &fakeAsker{fn: func(context.Context, string, string, map[string]any) (map[string]any, bool, error) {
			return nil, false, nil
		}},
		plugins: &fakePlugins{m: map[string]*plugin.Plugin{
			testPlugin: {ID: testPlugin, Enabled: true, Status: plugin.Running, Permissions: []string{Permission}},
		}},
	}
	h.svc = NewService(context.Background(), Deps{
		Plugins:  h.plugins,
		Runner:   h.asker,
		Users:    &fakeUsers{m: map[shared.UserID]bool{"u1": true, "u2": true}},
		Profiles: &fakeProfiles{m: map[shared.ProfileID]shared.UserID{"p1": "u1", "p2": "u2"}},
		Mapping:  h.store,
		Reports:  h.store,
		Matcher:  h.matcher,
		States:   h.states,
	})
	h.clock = testNow
	h.svc.now = func() time.Time {
		h.clockMu.Lock()
		defer h.clockMu.Unlock()
		return h.clock
	}
	return h
}

// begin opens a run by hand, with the mapping given, for the Ingest tests.
func (h *harness) begin(entries ...MappingEntry) {
	rn := &run{src: source{id: testSource}, byUser: map[string]MappingEntry{}, cache: newMatchCache(), users: map[string]*userAcc{},
		skipped: map[string]int{}, status: &Status{Running: true}}
	for _, e := range entries {
		rn.byUser[e.SourceUserID] = e
	}
	h.svc.mu.Lock()
	h.svc.runs[testPlugin] = rn
	h.svc.mu.Unlock()
}

// staged is what the hand-opened run gathered, in the order first met, as
// watch progress rows.
func (h *harness) staged() []*playback.WatchProgress {
	h.svc.mu.Lock()
	rn := h.svc.runs[testPlugin]
	h.svc.mu.Unlock()
	rn.ingestMu.Lock()
	defer rn.ingestMu.Unlock()
	var ids []string
	for sid := range rn.users {
		ids = append(ids, sid)
	}
	slices.Sort(ids)
	var out []*playback.WatchProgress
	for _, sid := range ids {
		acc := rn.users[sid]
		for _, k := range acc.order {
			st := acc.rows[k]
			wp := &playback.WatchProgress{ProfileID: k.ProfileID, MediaItemID: shared.MediaItemID(k.MediaItemID),
				Completed: st.Completed, PlayCount: st.PlayCount, LastPlayedAt: st.LastPlayedAt}
			if pos, err := shared.NewDurationMs(st.PositionMs); err == nil {
				wp.Position = pos
			}
			out = append(out, wp)
		}
	}
	return out
}

// unstage forgets what the hand-opened run gathered.
func (h *harness) unstage() {
	h.svc.mu.Lock()
	rn := h.svc.runs[testPlugin]
	h.svc.mu.Unlock()
	rn.ingestMu.Lock()
	rn.users = map[string]*userAcc{}
	rn.ingestMu.Unlock()
}

var alice = MappingEntry{SourceUserID: "src-alice", SourceUserName: "Alice", UserID: "u1", ProfileID: "p1"}

func movie(tmdb string) Record {
	return Record{SourceUserID: alice.SourceUserID, Kind: KindMovie, IDs: map[string]string{"tmdb": tmdb}, Played: true}
}

func (h *harness) movieAt(tmdb string, items ...string) {
	h.matcher.byID[typeMovie][ProviderID{Key: keyTMDB, Value: tmdb}] = items
}

// --- apply rules ---

func TestIngest_UnmappedUserWritesNothingAndIsReported(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	r := movie("10")
	r.SourceUserID = "src-bob"
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r, r})
	require.NoError(t, err)
	assert.Equal(t, Counts{Received: 2, SkippedUser: 2}, c)
	assert.Empty(t, h.staged())
	st, err := h.svc.Status(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	require.Len(t, st.SkippedUsers, 1)
	assert.Equal(t, SkippedUser{SourceUserID: "src-bob", Records: 2}, st.SkippedUsers[0])
}

func TestIngest_PositionUnderAMinuteIsIgnored(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	r := movie("10")
	r.Played = false
	r.PositionMs = 59_999
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Ignored)
	assert.Empty(t, h.staged())

	r.PositionMs = 60_000
	c, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Imported)
	got := h.staged()
	require.Len(t, got, 1)
	assert.False(t, got[0].Completed)
	assert.Equal(t, int64(60_000), got[0].Position.Milliseconds())
}

func TestIngest_NinetyPercentCountsAsPlayed(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	r := movie("10")
	r.Played = false
	r.DurationMs = 100 * 60_000
	r.PositionMs = 90 * 60_000
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	got := h.staged()
	require.Len(t, got, 1)
	assert.True(t, got[0].Completed)
	assert.Equal(t, 1, got[0].PlayCount)
	assert.Zero(t, got[0].Position.Milliseconds(), "a finished film resumes from the start")

	h.unstage()
	r.PositionMs = 89 * 60_000
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	got = h.staged()
	require.Len(t, got, 1)
	assert.False(t, got[0].Completed)
}

func TestIngest_PlayedKeepsARewatchPositionAndAtLeastOnePlay(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	h.movieAt("11", "m2")
	rewatch := movie("10")
	rewatch.PositionMs = 20 * 60_000
	rewatch.DurationMs = 100 * 60_000
	rewatch.PlayCount = 3
	short := movie("11")
	short.PositionMs = 30_000
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{rewatch, short})
	require.NoError(t, err)
	got := h.staged()
	require.Len(t, got, 2)
	assert.Equal(t, int64(20*60_000), got[0].Position.Milliseconds())
	assert.Equal(t, 3, got[0].PlayCount)
	assert.Zero(t, got[1].Position.Milliseconds())
	assert.Equal(t, 1, got[1].PlayCount)
}

func TestIngest_UnknownDateIsTheEpochAndAFutureOneIsNow(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	h.movieAt("11", "m2")
	unknown := movie("10")
	future := movie("11")
	future.LastPlayedAt = testNow.Add(24 * time.Hour)
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{unknown, future})
	require.NoError(t, err)
	got := h.staged()
	require.Len(t, got, 2)
	assert.True(t, got[0].LastPlayedAt.Equal(time.Unix(0, 0)), "got %v", got[0].LastPlayedAt)
	assert.True(t, got[1].LastPlayedAt.Equal(testNow))
}

func TestIngest_MultiEpisodeRangeIsCapped(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.byID[typeSeries][ProviderID{Key: keyTVDB, Value: "500"}] = []string{"s1"}
	for n := 1; n <= 15; n++ {
		h.matcher.episodes = append(h.matcher.episodes, EpisodeRef{SeriesID: "s1", ID: "e" + string(rune('a'+n)), Season: 2, Episode: n})
	}
	r := Record{SourceUserID: alice.SourceUserID, Kind: KindEpisode, ShowIDs: map[string]string{"tvdb": "500"},
		Season: 2, Episode: 1, EpisodeEnd: 2, Played: true}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Imported, "one record, however many rows")
	assert.Len(t, h.staged(), 2)

	h.unstage()
	r.EpisodeEnd = 15
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Len(t, h.staged(), maxEpisodeSpan)
}

func TestIngest_BatchDedupesKeepingTheNewestAndCompleted(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	older := movie("10")
	older.Played = true
	older.PlayCount = 4
	older.LastPlayedAt = testNow.Add(-48 * time.Hour)
	newer := movie("10")
	newer.Played = false
	newer.PositionMs = 5 * 60_000
	newer.LastPlayedAt = testNow.Add(-time.Hour)
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{older})
	require.NoError(t, err)
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{newer})
	require.NoError(t, err)
	batch := h.staged()
	require.Len(t, batch, 1, "one row per (profile, item) across the batches")
	assert.True(t, batch[0].Completed)
	assert.Equal(t, 4, batch[0].PlayCount)
	assert.True(t, batch[0].LastPlayedAt.Equal(newer.LastPlayedAt))
	assert.Equal(t, int64(5*60_000), batch[0].Position.Milliseconds())
}

func TestIngest_RefusedOutsideARunAndOverTheCap(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{movie("10")})
	require.ErrorIs(t, err, ErrNoImportRunning)
	h.begin(alice)
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, make([]Record, MaxRecordsPerCall+1))
	require.ErrorIs(t, err, ErrTooManyRecords)
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{{SourceUserID: alice.SourceUserID, Kind: "track"}})
	require.ErrorIs(t, err, ErrUnknownKind)
	_, err = h.svc.Ingest(context.Background(), "plg-other", testSource, []Record{movie("10")})
	assert.ErrorIs(t, err, ErrNoImportRunning, "a run is one plugin's")
}

// --- matching ---

func TestIngest_MovieByIDsThenTitleAndYear(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.byID[typeMovie][ProviderID{Key: keyIMDB, Value: "tt0133093"}] = []string{"m-imdb"}
	h.matcher.titles = []TitleEntry{
		{ID: "m-title", Type: typeMovie, Title: "Amélie", Year: 2001},
		{ID: "m-remake", Type: typeMovie, Title: "Amelie", Year: 2021},
		{ID: "s-same", Type: typeSeries, Title: "Amelie", Year: 2001},
	}
	byImdb := Record{SourceUserID: alice.SourceUserID, Kind: KindMovie, IDs: map[string]string{"Imdb": "133093"}, Played: true}
	byTitle := Record{SourceUserID: alice.SourceUserID, Kind: KindMovie, Title: "AMELIE!", Year: 2001, Played: true}
	noYear := Record{SourceUserID: alice.SourceUserID, Kind: KindMovie, Title: "Amelie", Played: true}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{byImdb, byTitle, noYear})
	require.NoError(t, err)
	assert.Equal(t, 2, c.Imported)
	assert.Equal(t, 1, c.Unmatched)
	got := h.staged()
	require.Len(t, got, 2)
	assert.Equal(t, shared.MediaItemID("m-imdb"), got[0].MediaItemID)
	assert.Equal(t, shared.MediaItemID("m-title"), got[1].MediaItemID)
	st, _ := h.svc.Status(context.Background(), testPlugin, testSource)
	require.Len(t, st.UnmatchedItems, 1)
	assert.Equal(t, UnmatchedItem{SourceUserName: "Alice", Kind: KindMovie, Title: "Amelie"}, st.UnmatchedItems[0])
}

func TestIngest_EpisodeOwnIDsEqualToTheShowsAreDropped(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.byID[typeEpisode][ProviderID{Key: keyTVDB, Value: "500"}] = []string{"wrong-episode"}
	r := Record{SourceUserID: alice.SourceUserID, Kind: KindEpisode, IDs: map[string]string{"tvdb": "500"},
		ShowIDs: map[string]string{"tvdb": "500"}, Season: 1, Episode: 1, Played: true}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Unmatched)
	assert.Empty(t, h.staged())
}

func TestIngest_SeriesTitleWithoutYearNeedsOneShow(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.titles = []TitleEntry{
		{ID: "s-a", Type: typeSeries, Title: "The Office", Year: 2001},
		{ID: "s-b", Type: typeSeries, Title: "The Office", Year: 2005},
		{ID: "s-c", Type: typeSeries, Title: "Dark", Year: 2017},
		{ID: "s-c2", Type: typeSeries, Title: "Dark", Year: 2017},
	}
	h.matcher.episodes = []EpisodeRef{
		{SeriesID: "s-a", ID: "a11", Season: 1, Episode: 1},
		{SeriesID: "s-b", ID: "b11", Season: 1, Episode: 1},
		{SeriesID: "s-c", ID: "c11", Season: 1, Episode: 1},
		{SeriesID: "s-c2", ID: "c2-11", Episode: 1, Direct: true},
	}
	office := Record{SourceUserID: alice.SourceUserID, Kind: KindEpisode, Title: "The Office", Season: 1, Episode: 1, Played: true}
	dark := Record{SourceUserID: alice.SourceUserID, Kind: KindEpisode, Title: "Dark", Season: 1, Episode: 1, Played: true}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{office, dark})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Unmatched, "two shows named The Office, no year: not guessed")
	var ids []string
	for _, wp := range h.staged() {
		ids = append(ids, string(wp.MediaItemID))
	}
	assert.ElementsMatch(t, []string{"c11", "c2-11"}, ids, "the same show in two libraries, one without season rows")
	assert.Equal(t, 1, h.matcher.titleIdx)

	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{dark})
	require.NoError(t, err)
	assert.Equal(t, 1, h.matcher.titleIdx, "the title index is read once per run")
}

func TestIngest_SeriesRenamedByMetadataMatchesItsFolderName(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.titles = []TitleEntry{
		{ID: "s-1", Type: typeSeries, Title: "Bulk: The Series", ScanTitle: "Bulk Show", Year: 2011},
	}
	h.matcher.episodes = []EpisodeRef{{SeriesID: "s-1", ID: "e-1-2", Season: 1, Episode: 2}}
	r := Record{SourceUserID: alice.SourceUserID, Kind: KindEpisode, Title: "Bulk Show", Season: 1, Episode: 2, Played: true}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 0, c.Unmatched)
	require.Len(t, h.staged(), 1)
	assert.Equal(t, "e-1-2", string(h.staged()[0].MediaItemID))
}

func TestIngest_IDProbesAreCachedPerRun(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.movieAt("10", "m1")
	_, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{movie("10"), movie("11")})
	require.NoError(t, err)
	calls := h.matcher.idCalls
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{movie("10"), movie("11")})
	require.NoError(t, err)
	assert.Equal(t, calls, h.matcher.idCalls, "a hit and a miss are both remembered")
}

func TestCleanIDs(t *testing.T) {
	got := cleanIDs(map[string]string{"TMDB": "0042", "imdb": "TT133093", "tvdb": "0", "plex": "abc", "Tvdb": "none"})
	assert.Equal(t, []ProviderID{{Key: keyIMDB, Value: "tt0133093"}, {Key: keyTMDB, Value: "42"}}, got)
}

// --- mapping ---

func TestSetMapping_Validates(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	cases := []struct {
		name    string
		entries []MappingEntry
		reason  string
	}{
		{"empty source id", []MappingEntry{{SourceUserID: " ", UserID: "u1", ProfileID: "p1"}}, MappingSourceRequired},
		{"duplicate", []MappingEntry{alice, alice}, MappingDuplicate},
		{"unknown user", []MappingEntry{{SourceUserID: "x", UserID: "nobody", ProfileID: "p1"}}, MappingUserNotFound},
		{"another user's profile", []MappingEntry{{SourceUserID: "x", UserID: "u1", ProfileID: "p2"}}, MappingProfileMismatch},
		{"too large", make([]MappingEntry, MaxMappingEntries+1), MappingTooLarge},
	}
	for _, tc := range cases {
		_, err := h.svc.SetMapping(ctx, testPlugin, testSource, tc.entries)
		var me *MappingError
		require.ErrorAs(t, err, &me, tc.name)
		assert.Equal(t, tc.reason, me.Reason, tc.name)
	}
	assert.Empty(t, h.store.mapping[testPlugin+"/"+testSource])
	got, err := h.svc.SetMapping(ctx, testPlugin, testSource, []MappingEntry{alice})
	require.NoError(t, err)
	assert.Equal(t, []MappingEntry{alice}, got)

	h.plugins.m["plg-plain"] = &plugin.Plugin{ID: "plg-plain", Enabled: true, Status: plugin.Running}
	_, err = h.svc.SetMapping(ctx, "plg-plain", testSource, []MappingEntry{alice})
	assert.ErrorIs(t, err, ErrNotImportPlugin)
}

func TestListSourceUsers_SurfacesThePluginsError(t *testing.T) {
	h := newHarness(t)
	h.asker.fn = func(_ context.Context, _, event string, _ map[string]any) (map[string]any, bool, error) {
		require.Equal(t, UsersEvent, event)
		return map[string]any{"error": "blocked by the server's network settings"}, true, nil
	}
	_, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	var pe *PluginError
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, "blocked by the server's network settings", pe.Message)

	h.asker.fn = func(context.Context, string, string, map[string]any) (map[string]any, bool, error) {
		return map[string]any{"users": []any{
			map[string]any{"id": "a", "name": "Alice"}, map[string]any{"id": float64(1), "name": "Owner"},
			map[string]any{"id": "", "name": "nobody"}, "junk",
		}}, true, nil
	}
	users, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, []SourceUser{{ID: "a", Name: "Alice"}, {ID: "1", Name: "Owner"}}, users)

	h.plugins.m[testPlugin].Enabled = false
	_, err = h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	assert.ErrorIs(t, err, ErrPluginNotRunning)
}

// --- preview run ---

// waitPhase waits for the preview run to end.
func waitPhase(t *testing.T, s *Service) Status {
	t.Helper()
	var st Status
	require.Eventually(t, func() bool {
		var err error
		st, err = s.Status(context.Background(), testPlugin, testSource)
		require.NoError(t, err)
		return st.Phase != PhasePreviewing
	}, 5*time.Second, 5*time.Millisecond, "the preview run ends")
	return st
}

// preview maps the entries, has the plugin send the records of each user,
// and returns the ready preview.
func (h *harness) preview(t *testing.T, entries []MappingEntry, records ...Record) *Preview {
	t.Helper()
	ctx := context.Background()
	_, err := h.svc.SetMapping(ctx, testPlugin, testSource, entries)
	require.NoError(t, err)
	h.asker.fn = func(ctx context.Context, pluginID, event string, payload map[string]any) (map[string]any, bool, error) {
		var mine []Record
		for _, r := range records {
			if r.SourceUserID == payload["source_user_id"] {
				mine = append(mine, r)
			}
		}
		if _, ingErr := h.svc.Ingest(ctx, pluginID, testSource, mine); ingErr != nil {
			return nil, false, ingErr
		}
		return map[string]any{"sent": float64(len(mine))}, true, nil
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.NoError(t, err)
	st := waitPhase(t, h.svc)
	require.Equal(t, PhasePreviewReady, st.Phase, "errors: %v", st.Errors)
	pv, err := h.svc.GetPreview(ctx, testPlugin, testSource)
	require.NoError(t, err)
	require.NotNil(t, pv)
	return pv
}

var bob = MappingEntry{SourceUserID: "src-bob", SourceUserName: "Bob", UserID: "u2", ProfileID: "p2"}

func movieFor(who MappingEntry, tmdb string, played bool, posMs int64, count int, at time.Time) Record {
	return Record{SourceUserID: who.SourceUserID, Kind: KindMovie, IDs: map[string]string{"tmdb": tmdb},
		Played: played, PositionMs: posMs, DurationMs: 120 * 60_000, PlayCount: count, LastPlayedAt: at}
}

func TestStartPreview_RunsEachUserContinuesAfterAnErrorAndWritesNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.movieAt("10", "m1")
	carol := MappingEntry{SourceUserID: "src-carol", SourceUserName: "Carol", UserID: "u2", ProfileID: "p2"}

	_, err := h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.ErrorIs(t, err, ErrEmptyMapping)
	st, err := h.svc.Status(ctx, testPlugin, testSource)
	require.NoError(t, err)
	assert.True(t, st.NeverRun)
	assert.Equal(t, PhaseIdle, st.Phase)

	_, err = h.svc.SetMapping(ctx, testPlugin, testSource, []MappingEntry{alice, bob, carol})
	require.NoError(t, err)
	var asked []string
	release := make(chan struct{})
	h.asker.users = []plugin.HistoryUser{}
	h.asker.fn = func(ctx context.Context, pluginID, event string, payload map[string]any) (map[string]any, bool, error) {
		require.Equal(t, ExportEvent, event)
		src := payload["source_user_id"].(string)
		asked = append(asked, src)
		switch src {
		case "src-alice":
			<-release
			if _, ingErr := h.svc.Ingest(ctx, pluginID, testSource, []Record{movie("10")}); ingErr != nil {
				return nil, false, ingErr
			}
			return map[string]any{"sent": float64(1)}, true, nil
		case "src-bob":
			return map[string]any{"sent": float64(0), "error": "the source server answered 503"}, true, nil
		}
		r := movie("10")
		r.SourceUserID = "src-carol"
		_, ingErr := h.svc.Ingest(ctx, pluginID, testSource, []Record{r, {SourceUserID: "src-nobody", Kind: KindMovie}})
		return map[string]any{"sent": float64(2)}, true, ingErr
	}
	started, err := h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.NoError(t, err)
	assert.True(t, started.Running)
	assert.Equal(t, PhasePreviewing, started.Phase)
	assert.Equal(t, 3, started.UsersTotal)
	_, err = h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.ErrorIs(t, err, ErrImportRunning)
	close(release)
	st = waitPhase(t, h.svc)

	assert.Equal(t, []string{"src-alice", "src-bob", "src-carol"}, asked)
	assert.Equal(t, PhasePreviewReady, st.Phase)
	assert.NotEmpty(t, st.PreviewID)
	assert.True(t, st.PreviewExpiresAt.Equal(testNow.Add(PreviewTTL)))
	assert.Equal(t, 3, st.UsersDone)
	assert.Equal(t, Counts{Received: 3, Imported: 2, SkippedUser: 1}, st.Counts)
	assert.Equal(t, []string{"Bob: the source server answered 503"}, st.Errors)

	assert.Zero(t, h.states.writes, "a preview writes nothing")
	assert.Zero(t, h.states.locked)
	rep, _ := h.store.GetReport(ctx, testPlugin, testSource)
	assert.Nil(t, rep, "no report before an apply")

	pv, err := h.svc.GetPreview(ctx, testPlugin, testSource)
	require.NoError(t, err)
	require.Len(t, pv.Users, 3)
	assert.Equal(t, st.PreviewID, pv.ID)
	assert.Equal(t, 1, pv.Users[0].Tally.NewlyWatched)
	assert.Equal(t, 0, pv.Users[1].Received)
	assert.Equal(t, 1, pv.Users[2].Matched)
	assert.Equal(t, 2, pv.Tally.Changes)
	require.Len(t, pv.SkippedUsers, 1)
	assert.Equal(t, "src-nobody", pv.SkippedUsers[0].SourceUserID)

	_, err = h.svc.Ingest(ctx, testPlugin, testSource, []Record{movie("10")})
	require.ErrorIs(t, err, ErrNoImportRunning, "a batch after the run is refused")
	assert.False(t, h.svc.Active(testPlugin))
}

func TestStartPreview_AskFailureIsRecordedAndTheRunGoesOn(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_, err := h.svc.SetMapping(ctx, testPlugin, testSource, []MappingEntry{alice, bob})
	require.NoError(t, err)
	n := 0
	h.asker.users = []plugin.HistoryUser{}
	h.asker.fn = func(context.Context, string, string, map[string]any) (map[string]any, bool, error) {
		n++
		if n == 1 {
			return nil, false, errors.New("plugin crashed")
		}
		return map[string]any{"sent": float64(0)}, true, nil
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.NoError(t, err)
	st := waitPhase(t, h.svc)
	assert.Equal(t, 2, n)
	assert.Equal(t, 2, st.UsersDone)
	assert.Equal(t, []string{"Alice: plugin crashed"}, st.Errors)
	pv, err := h.svc.GetPreview(ctx, testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice: plugin crashed"}, pv.Errors)
}

func TestStartPreview_RefusesAPluginThatIsNotRunning(t *testing.T) {
	h := newHarness(t)
	h.plugins.m[testPlugin].Status = plugin.Stopped
	_, err := h.svc.StartPreview(context.Background(), testPlugin, testSource, "admin")
	require.ErrorIs(t, err, ErrPluginNotRunning)
	_, err = h.svc.StartPreview(context.Background(), "plg-missing", testSource, "admin")
	assert.ErrorIs(t, err, ErrPluginNotFound)
}

// --- conflict rules ---

func TestResolve(t *testing.T) {
	t0 := testNow.Add(-48 * time.Hour)
	t1 := testNow.Add(-24 * time.Hour)
	none := WatchState{}
	cases := []struct {
		name  string
		evey  WatchState
		imp   WatchState
		final WatchState
		write bool
	}{
		{"no Evey state: the import as is",
			none, WatchState{Completed: true, PlayCount: 2, LastPlayedAt: t0},
			WatchState{Exists: true, Completed: true, PlayCount: 2, LastPlayedAt: t0}, true},
		{"never unmarks, a newer position replaces",
			WatchState{Exists: true, Completed: true, PlayCount: 2, LastPlayedAt: t0}, WatchState{PositionMs: 9, LastPlayedAt: t1},
			WatchState{Exists: true, Completed: true, PositionMs: 9, PlayCount: 2, LastPlayedAt: t1}, true},
		{"an older position is kept, the completion counts one more play",
			WatchState{Exists: true, PositionMs: 50, LastPlayedAt: t1}, WatchState{Completed: true, PlayCount: 1, LastPlayedAt: t0},
			WatchState{Exists: true, Completed: true, PositionMs: 50, PlayCount: 1, LastPlayedAt: t1}, true},
		{"the completion takes the import's count when higher",
			WatchState{Exists: true, PlayCount: 1, LastPlayedAt: t1}, WatchState{Completed: true, PlayCount: 5, LastPlayedAt: t0},
			WatchState{Exists: true, Completed: true, PlayCount: 5, LastPlayedAt: t1}, true},
		{"the same date keeps Evey's position",
			WatchState{Exists: true, PositionMs: 50, LastPlayedAt: t1}, WatchState{PositionMs: 70, LastPlayedAt: t1},
			WatchState{Exists: true, PositionMs: 50, LastPlayedAt: t1}, false},
		{"watched on both sides, nothing more: not written",
			WatchState{Exists: true, Completed: true, PlayCount: 3, LastPlayedAt: t1}, WatchState{Completed: true, PlayCount: 2, LastPlayedAt: t0},
			WatchState{Exists: true, Completed: true, PlayCount: 3, LastPlayedAt: t1}, false},
		{"watched on both sides, a higher count is written",
			WatchState{Exists: true, Completed: true, PlayCount: 1, LastPlayedAt: t1}, WatchState{Completed: true, PlayCount: 4, LastPlayedAt: t0},
			WatchState{Exists: true, Completed: true, PlayCount: 4, LastPlayedAt: t1}, true},
	}
	for _, tc := range cases {
		final, write := Resolve(tc.evey, tc.imp)
		assert.Equal(t, tc.write, write, tc.name)
		assert.True(t, sameState(tc.final, final), "%s: got %+v", tc.name, final)
	}
}

// --- apply ---

func TestApply_WritesExactlyThePreviewRowsAndConsumesIt(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, n := range []string{"1", "2", "3", "4"} {
		h.movieAt("10"+n, "m"+n)
	}
	h.matcher.names = map[string]ItemTitle{"m1": {Kind: KindMovie, Title: "First"}}
	old, recent := testNow.Add(-30*24*time.Hour), testNow.Add(-time.Hour)
	h.states.set("p1", "m2", WatchState{PositionMs: 50 * 60_000, LastPlayedAt: recent})       // newer here
	h.states.set("p1", "m3", WatchState{PositionMs: 10 * 60_000, LastPlayedAt: old})          // older here
	h.states.set("p1", "m4", WatchState{Completed: true, PlayCount: 2, LastPlayedAt: recent}) // watched here

	pv := h.preview(t, []MappingEntry{alice},
		movieFor(alice, "101", true, 0, 2, old),
		movieFor(alice, "102", false, 20*60_000, 0, old),
		movieFor(alice, "103", false, 30*60_000, 0, recent),
		movieFor(alice, "104", true, 0, 1, old),
	)
	require.Len(t, pv.Users, 1)
	u := pv.Users[0]
	// m1's count goes to 2, but it is newly watched: counted as that alone.
	assert.Equal(t, Tally{NewlyWatched: 1, AlreadyWatched: 1, PositionsReplaced: 1, PositionsKept: 1, Changes: 2}, u.Tally)
	assert.Equal(t, "u1", u.UserName)
	assert.Equal(t, "Profile p1", u.ProfileName)
	require.Len(t, u.Items, 2)
	assert.Equal(t, ChangePositionReplaced, u.Items[0].Change, "the replaced positions first")
	assert.Equal(t, "m3", u.Items[0].MediaItemID)
	assert.Equal(t, int64(10*60_000), u.Items[0].Evey.PositionMs)
	assert.Equal(t, int64(30*60_000), u.Items[0].Final.PositionMs)
	assert.Equal(t, ChangeWatched, u.Items[1].Change)
	assert.Equal(t, "First", u.Items[1].Title)
	assert.False(t, u.Items[1].Evey.Exists)
	assert.Equal(t, 1, pv.Tally.PositionsReplaced)
	before := h.states.get("p1", "m2")

	st, err := h.svc.Apply(ctx, testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	assert.Equal(t, PhaseApplied, st.Phase)
	assert.Equal(t, 1, h.states.writes)
	assert.Equal(t, 1, h.states.locked, "checked under lock")
	require.Len(t, h.states.updates, 1)
	require.Len(t, h.states.inserts, 1)
	for _, it := range u.Items {
		got := h.states.get(alice.ProfileID, it.MediaItemID)
		assert.True(t, sameState(it.Final, got), "%s: wrote %+v, the preview showed %+v", it.MediaItemID, got, it.Final)
	}
	assert.Equal(t, before, h.states.get("p1", "m2"), "a kept row is not written")

	rep := waitReport(t, h.store)
	assert.Equal(t, Counts{Received: 4, Imported: 4}, rep.Counts)
	assert.Equal(t, 1, rep.UsersDone)
	st, err = h.svc.Status(ctx, testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, PhaseApplied, st.Phase)
	assert.Empty(t, st.PreviewID)

	_, err = h.svc.Apply(ctx, testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewMissing, "a preview applies once")
	gone, err := h.svc.GetPreview(ctx, testPlugin, testSource)
	require.NoError(t, err)
	assert.Nil(t, gone)
}

func TestApply_RePreviewAfterApplyShowsNoChange(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.movieAt("101", "m1")
	h.movieAt("102", "m2")
	h.states.set("p1", "m2", WatchState{Completed: true, PositionMs: 0, PlayCount: 1, LastPlayedAt: testNow.Add(-72 * time.Hour)})
	recs := []Record{
		movieFor(alice, "101", true, 0, 3, testNow.Add(-48*time.Hour).Add(123*time.Nanosecond)),
		movieFor(alice, "102", false, 15*60_000, 0, testNow.Add(-time.Hour)),
	}
	pv := h.preview(t, []MappingEntry{alice}, recs...)
	require.Equal(t, 2, pv.Tally.Changes)
	_, err := h.svc.Apply(ctx, testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)

	again := h.preview(t, []MappingEntry{alice}, recs...)
	assert.Zero(t, again.Tally.Changes, "the same history twice changes nothing")
	assert.Empty(t, again.Users[0].Items)
	_, err = h.svc.Apply(ctx, testPlugin, testSource, again.ID, nil, nil, "admin")
	require.NoError(t, err)
	assert.Equal(t, 1, h.states.writes, "an empty apply writes no row")
}

func TestApply_ExpiredPreviewIsRefused(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m1")
	pv := h.preview(t, []MappingEntry{alice}, movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)))
	h.advance(PreviewTTL)
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewExpired)
	assert.Zero(t, h.states.writes)
	got, err := h.svc.GetPreview(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	assert.Nil(t, got)
	st, err := h.svc.Status(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, PhaseIdle, st.Phase)

	h.svc.dropExpired(srcKey{testPlugin, testSource}, pv.ID)
	_, err = h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewExpired, "still told apart from a missing one once its rows are freed")
	_, err = h.svc.Apply(context.Background(), testPlugin, testSource, "hip-other", nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewMissing)
}

func TestApply_ExcludedUserIsNotWritten(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m1")
	pv := h.preview(t, []MappingEntry{alice, bob},
		movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)),
		movieFor(bob, "101", true, 0, 1, testNow.Add(-time.Hour)),
	)
	require.Equal(t, 2, pv.Tally.Changes)
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, []string{bob.SourceUserID}, nil, "admin")
	require.NoError(t, err)
	assert.True(t, h.states.get("p1", "m1").Completed)
	assert.False(t, h.states.get("p2", "m1").Exists, "the excluded user is not written")
	rep := waitReport(t, h.store)
	assert.Equal(t, 1, rep.UsersTotal)
}

func TestApply_StaleEveyStateRefusesEverything(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m1")
	h.movieAt("102", "m2")
	h.states.set("p1", "m1", WatchState{PositionMs: 5 * 60_000, LastPlayedAt: testNow.Add(-48 * time.Hour)})
	pv := h.preview(t, []MappingEntry{alice},
		movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)),
		movieFor(alice, "102", true, 0, 1, testNow.Add(-time.Hour)),
	)
	// Watched on: the position moved after the preview.
	h.states.set("p1", "m1", WatchState{PositionMs: 6 * 60_000, LastPlayedAt: testNow.Add(-time.Minute)})
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewStale)
	assert.Zero(t, h.states.writes)
	assert.False(t, h.states.get("p1", "m2").Exists, "nothing written, not even the rows that did not move")
	rep, _ := h.store.GetReport(context.Background(), testPlugin, testSource)
	assert.Nil(t, rep)

	// A row the preview saw absent that appears before the lock.
	h2 := newHarness(t)
	h2.movieAt("101", "m1")
	pv2 := h2.preview(t, []MappingEntry{alice}, movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)))
	h2.states.beforeLock = func() { h2.states.set("p1", "m1", WatchState{PositionMs: 1, LastPlayedAt: testNow}) }
	_, err = h2.svc.Apply(context.Background(), testPlugin, testSource, pv2.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewStale)
	assert.Zero(t, h2.states.writes)
}

func TestApply_MappingChangedIsRefused(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.movieAt("101", "m1")
	pv := h.preview(t, []MappingEntry{alice, bob},
		movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)),
		movieFor(bob, "101", true, 0, 1, testNow.Add(-time.Hour)),
	)
	moved := bob
	moved.UserID, moved.ProfileID = "u1", "p1"
	_, err := h.svc.SetMapping(ctx, testPlugin, testSource, []MappingEntry{alice, moved})
	require.NoError(t, err)
	_, err = h.svc.Apply(ctx, testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrMappingChanged)
	assert.Zero(t, h.states.writes)

	_, err = h.svc.Apply(ctx, testPlugin, testSource, pv.ID, []string{bob.SourceUserID}, nil, "admin")
	require.NoError(t, err, "the changed user excluded, the others apply")
	assert.True(t, h.states.get("p1", "m1").Completed)
	assert.False(t, h.states.get("p2", "m1").Exists)
}

func TestApply_TwoSourceUsersOnOneProfileWriteOneMergedRow(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m1")
	alt := MappingEntry{SourceUserID: "src-alt", SourceUserName: "Alt", UserID: "u1", ProfileID: "p1"}
	pv := h.preview(t, []MappingEntry{alice, alt},
		movieFor(alice, "101", true, 0, 2, testNow.Add(-48*time.Hour)),
		movieFor(alt, "101", false, 30*60_000, 0, testNow.Add(-time.Hour)),
	)
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, nil, "admin")
	require.NoError(t, err)
	got := h.states.get("p1", "m1")
	assert.True(t, got.Completed)
	assert.Equal(t, 2, got.PlayCount)
	assert.Equal(t, int64(30*60_000), got.PositionMs)
	assert.Len(t, h.states.inserts, 1)
}

func TestDiscardAndNewPreviewReplaceTheOld(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.movieAt("101", "m1")
	rec := movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour))
	first := h.preview(t, []MappingEntry{alice}, rec)
	second := h.preview(t, []MappingEntry{alice}, rec)
	assert.NotEqual(t, first.ID, second.ID)
	_, err := h.svc.Apply(ctx, testPlugin, testSource, first.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewMissing, "a new preview replaces the old one")
	require.NoError(t, h.svc.DiscardPreview(ctx, testPlugin, testSource))
	_, err = h.svc.Apply(ctx, testPlugin, testSource, second.ID, nil, nil, "admin")
	require.ErrorIs(t, err, ErrPreviewMissing)
	assert.Zero(t, h.states.writes)
}

// --- matching by file ---

func (f *fakeMatcher) FileIndex(context.Context) ([]FileEntry, error) {
	f.fileIdx++
	return f.files, nil
}

func fileRec(kind string, files ...SourceFile) Record {
	return Record{SourceUserID: alice.SourceUserID, Kind: kind, Files: files, Played: true}
}

func stagedIDs(h *harness) []string {
	var out []string
	for _, wp := range h.staged() {
		out = append(out, string(wp.MediaItemID))
	}
	return out
}

func TestIngest_FileMatchWinsOverDivergentIDs(t *testing.T) {
	h := newHarness(t)
	h.movieAt("603", "m-other")
	h.matcher.files = []FileEntry{{MediaItemID: "m-file", Path: "/media/films/The Matrix (1999)/matrix.mkv",
		RelativePath: "The Matrix (1999)/matrix.mkv", Size: 1000, IDs: map[string]string{"tmdb": "604"}}}
	h.matcher.names = map[string]ItemTitle{"m-file": {Kind: KindMovie, Title: "The Matrix Reloaded"}}
	r := fileRec(KindMovie, SourceFile{Path: `D:\Movies\The Matrix (1999)\matrix.mkv`, RelativePath: `The Matrix (1999)\matrix.mkv`})
	r.IDs, r.Title, r.Year = map[string]string{"tmdb": "603"}, "The Matrix", 1999
	pv := h.preview(t, []MappingEntry{alice}, r)
	require.Len(t, pv.Users, 1)
	u := pv.Users[0]
	require.Len(t, u.Items, 1)
	assert.Equal(t, "m-file", u.Items[0].MediaItemID, "the history goes to the file's item, the ids pointing elsewhere are ignored")
	assert.Equal(t, 1, u.MatchedByFile)
	assert.Zero(t, u.MatchedByIDs)
	assert.Equal(t, 1, u.DivergentIDs)
	require.Len(t, u.DivergentItems, 1)
	assert.Equal(t, DivergentItem{MediaItemID: "m-file", Kind: KindMovie, Title: "The Matrix Reloaded",
		SourceTitle: "The Matrix", SourceIDs: map[string]string{"tmdb": "603"}, EveyIDs: map[string]string{"tmdb": "604"}}, u.DivergentItems[0])
	assert.Zero(t, h.matcher.idCalls, "a record its file matched asks no id")
}

func TestIngest_RelativePathMatchesAcrossDifferentMounts(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-a", Path: "/media/films/Amélie (2001)/Amélie.mkv", RelativePath: "Amélie (2001)/Amélie.mkv", Size: 5},
		{MediaItemID: "m-b", Path: "/media/films/Brazil (1985)/brazil.mkv", RelativePath: "Brazil (1985)/brazil.mkv", Size: 6},
	}
	// Decomposed accents and another case on the source: NFC, then a
	// case-insensitive compare naming one item.
	same := fileRec(KindMovie, SourceFile{Path: "/data/movies/Ame\u0301lie (2001)/Ame\u0301lie.mkv", RelativePath: "/Ame\u0301lie (2001)/Ame\u0301lie.mkv"})
	folded := fileRec(KindMovie, SourceFile{Path: "/srv/x/brazil (1985)/Brazil.MKV", RelativePath: "brazil (1985)/Brazil.MKV"})
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{same, folded})
	require.NoError(t, err)
	assert.Equal(t, 2, c.Imported)
	assert.Equal(t, []string{"m-a", "m-b"}, stagedIDs(h))
	_, err = h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{same})
	require.NoError(t, err)
	assert.Equal(t, 1, h.matcher.fileIdx, "the file index is read once per run")
}

func TestIngest_CaseInsensitivePathNamingTwoItemsIsNotGuessed(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-1", RelativePath: "Film/film.mkv"},
		{MediaItemID: "m-2", RelativePath: "film/Film.mkv"},
	}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{fileRec(KindMovie, SourceFile{RelativePath: "FILM/FILM.mkv"})})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Unmatched)
}

func TestIngest_FileNameAndSizeWhenTheRelativePathIsUnknown(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-small", Path: "/media/a/Heat (1995)/movie.mkv", RelativePath: "Heat (1995)/movie.mkv", Size: 700},
		{MediaItemID: "m-big", Path: "/media/a/Ran (1985)/movie.mkv", RelativePath: "Ran (1985)/movie.mkv", Size: 900},
		{MediaItemID: "m-out", Path: "/elsewhere/outside.mkv", Size: 42},
	}
	big := fileRec(KindMovie, SourceFile{Path: "/other/server/movie.mkv", Size: 900})
	moved := fileRec(KindMovie, SourceFile{Path: "/x/Renamed folder/movie.mkv", RelativePath: "Renamed folder/movie.mkv", Size: 700})
	outside := fileRec(KindMovie, SourceFile{Path: `C:\films\outside.mkv`, Size: 42})
	noSize := fileRec(KindMovie, SourceFile{Path: "/other/movie.mkv"})
	wrongSize := fileRec(KindMovie, SourceFile{Path: "/other/movie.mkv", Size: 800})
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{big, moved, outside, noSize, wrongSize})
	require.NoError(t, err)
	assert.Equal(t, 3, c.Imported)
	assert.Equal(t, 2, c.Unmatched, "a shared file name needs its size to tell the files apart")
	assert.Equal(t, []string{"m-big", "m-small", "m-out"}, stagedIDs(h))
}

func TestIngest_FileNameAndSizeOfTwoItemsIsNotGuessed(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-1", RelativePath: "A/movie.mkv", Size: 700},
		{MediaItemID: "m-2", RelativePath: "B/movie.mkv", Size: 700},
	}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{fileRec(KindMovie, SourceFile{Path: "/x/movie.mkv", Size: 700})})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Unmatched)
}

func TestIngest_NoFileMatchFallsBackToIDsThenTitle(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m-ids")
	h.matcher.titles = []TitleEntry{{ID: "m-title", Type: typeMovie, Title: "Heat", Year: 1995}}
	h.matcher.files = []FileEntry{{MediaItemID: "m-file", RelativePath: "Other/other.mkv", Size: 1}}
	byIDs := fileRec(KindMovie, SourceFile{RelativePath: "Gone/gone.mkv", Size: 9})
	byIDs.IDs = map[string]string{"tmdb": "101"}
	byTitle := fileRec(KindMovie, SourceFile{RelativePath: "Heat/heat.mkv", Size: 9})
	byTitle.Title, byTitle.Year = "Heat", 1995
	pv := h.preview(t, []MappingEntry{alice}, byIDs, byTitle)
	u := pv.Users[0]
	var got []string
	for _, it := range u.Items {
		got = append(got, it.MediaItemID)
	}
	assert.ElementsMatch(t, []string{"m-ids", "m-title"}, got)
	assert.Equal(t, [4]int{0, 1, 1, 0}, [4]int{u.MatchedByFile, u.MatchedByIDs, u.MatchedByTitle, u.DivergentIDs})
}

func TestIngest_MultiVersionFilmMatchesBothFiles(t *testing.T) {
	h := newHarness(t)
	h.begin(alice)
	h.matcher.files = []FileEntry{
		{MediaItemID: "m-hd", RelativePath: "Dune (2021)/Dune - 1080p.mkv", Size: 10, IDs: map[string]string{"tmdb": "438631"}},
		{MediaItemID: "m-4k", RelativePath: "Dune 4K/Dune - 2160p.mkv", Size: 50, IDs: map[string]string{"tmdb": "438631"}},
	}
	r := fileRec(KindMovie,
		SourceFile{RelativePath: "Dune (2021)/Dune - 1080p.mkv", Size: 10},
		SourceFile{Path: "/films/Dune - 2160p.mkv", Size: 50})
	r.IDs = map[string]string{"tmdb": "438631"}
	c, err := h.svc.Ingest(context.Background(), testPlugin, testSource, []Record{r})
	require.NoError(t, err)
	assert.Equal(t, 1, c.Imported)
	assert.Equal(t, []string{"m-hd", "m-4k"}, stagedIDs(h))
}

func TestIngest_EpisodeByFileNeedsNoNumbers(t *testing.T) {
	h := newHarness(t)
	h.matcher.files = []FileEntry{{MediaItemID: "e-7", RelativePath: "Show/Season 1/Show - pilot.mkv", Size: 3,
		IDs: map[string]string{"tmdb": "70"}, ShowIDs: map[string]string{"thetvdb": "500"}}}
	r := fileRec(KindEpisode, SourceFile{RelativePath: "Show/Season 1/Show - pilot.mkv"})
	r.ShowIDs = map[string]string{"tvdb": "501"}
	pv := h.preview(t, []MappingEntry{alice}, r)
	u := pv.Users[0]
	require.Len(t, u.Items, 1)
	assert.Equal(t, "e-7", u.Items[0].MediaItemID)
	assert.Equal(t, 1, u.MatchedByFile)
	assert.Equal(t, 1, u.DivergentIDs)
	assert.Equal(t, map[string]string{"show.thetvdb": "501"}, u.DivergentItems[0].SourceIDs)
}

func TestRelativeToRoot(t *testing.T) {
	roots := []string{"/media", "/media/films/", "/srv/tv"}
	assert.Equal(t, "A/a.mkv", RelativeToRoot("/media/films/A/a.mkv", roots), "the deepest root")
	assert.Equal(t, "x.mkv", RelativeToRoot("/srv/tv/x.mkv", roots))
	assert.Empty(t, RelativeToRoot("/srv/tvshows/x.mkv", roots), "a sibling sharing a prefix is not inside")
	assert.Empty(t, RelativeToRoot("/other/x.mkv", roots))
	assert.Equal(t, "a/b.mkv", RelativeToRoot("/a/b.mkv", []string{"/"}))
}

func TestNormalizePath(t *testing.T) {
	assert.Equal(t, "Am\u00e9lie/a.mkv", normalizePath("\\Ame\u0301lie\\.\\a.mkv"))
	assert.Equal(t, "a/b.mkv", normalizePath("./a//b.mkv"))
	assert.Empty(t, normalizePath("  "))
}
