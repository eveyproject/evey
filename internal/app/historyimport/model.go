// Package historyimport brings the watch state of another media server into
// Evey's profiles, through a plugin holding the "history.import" permission.
//
// A plugin may hold several sources (granted LAN servers, see
// plugin.LanDestination); everything here is per (plugin, source): the
// mapping, the preview, the apply and the report. Previews of two sources of
// one plugin may coexist, but one preview runs per plugin at a time.
//
// The administrator maps each user of the source server to one Evey profile,
// then runs an import in two steps. The preview: the core asks the plugin for
// each mapped user in turn ("history.export"), the plugin pages through its
// server and hands the records back through HostService.ImportWatchHistory,
// and the core matches each record to the libraries and computes, against the
// current Evey state, what the import would write, writing nothing. The
// apply: the administrator reviews the preview, may exclude source users, and
// the core writes exactly what the preview showed, refusing when the preview
// expired, the mapping changed, or an Evey state it covers changed meanwhile.
// An import never un-completes an item nor moves back a newer local position,
// so importing the same history twice changes nothing.
package historyimport

import (
	"context"
	"errors"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// Permission is the manifest permission an import plugin declares.
const Permission = "history.import"

// Events the plugin answers through OnEvent.
const (
	UsersEvent  = "history.users"
	ExportEvent = "history.export"
)

// Record kinds.
const (
	KindMovie   = "movie"
	KindEpisode = "episode"
)

// Batch caps of ImportWatchHistory: records and playlists per call, items
// per playlist.
const (
	MaxRecordsPerCall   = 500
	MaxPlaylistsPerCall = 50
	MaxPlaylistItems    = 2000
)

var (
	ErrPluginNotFound   = errors.New("plugin not found")
	ErrNotImportPlugin  = errors.New("plugin does not hold the history.import permission")
	ErrPluginNotRunning = errors.New("plugin is not enabled and running")
	ErrImportRunning    = errors.New("a history import is already running for this plugin")
	ErrNoImportRunning  = errors.New("no history import is running for this plugin")
	// ErrSourceRequired: no source id given; ErrSourceNotFound: the plugin
	// has no such source; ErrSourceMismatch: records for another source than
	// the running preview's.
	ErrSourceRequired = errors.New("a source id is required")
	ErrSourceNotFound = errors.New("no such source for this plugin")
	ErrSourceMismatch = errors.New("the records name another source than the running history import")
	// The apply refusals: the administrator simulates again.
	ErrPreviewMissing = errors.New("no such history import preview")
	ErrPreviewExpired = errors.New("the history import preview expired")
	ErrPreviewStale   = errors.New("a watch state of the preview changed since it was built")
	ErrMappingChanged = errors.New("the mapping of a previewed source user changed")
	ErrEmptyMapping   = errors.New("no source user is mapped")
	ErrTooManyRecords = errors.New("too many records in one call")
	ErrUnknownKind    = errors.New("unknown record kind")
)

// MappingError is a refused mapping: Reason says which rule, Value the
// offending entry (a source user id, a user id or a profile id).
type MappingError struct {
	Reason string
	Value  string
}

// Mapping refusal reasons.
const (
	MappingTooLarge        = "too_large"
	MappingSourceRequired  = "source_required"
	MappingDuplicate       = "duplicate"
	MappingUserNotFound    = "user_not_found"
	MappingProfileMismatch = "profile_mismatch"
)

func (e *MappingError) Error() string {
	return "invalid history import mapping: " + e.Reason + " " + e.Value
}

// LanguagesError refuses an apply asked to write the languages of a source
// user the preview offers none for: excluded, unknown, without a language
// change, or a second user on the same profile with other languages.
type LanguagesError struct{ SourceUserID string }

func (e *LanguagesError) Error() string {
	return "history import: no language change to apply for source user " + e.SourceUserID
}

// PluginError is the plugin's own explanation of a failure, shown to the
// administrator as the plugin wrote it.
type PluginError struct{ Message string }

func (e *PluginError) Error() string { return "plugin: " + e.Message }

// SourceUser is a user of the source server. The picture and languages are
// checked and normalized (sourceinfo.go); the suggestion is the Evey user and
// profile its name points to, empty when none.
type SourceUser struct {
	ID                 string
	Name               string
	AvatarDataURL      string
	AudioLanguage      string
	SubtitleLanguage   string
	SubtitleMode       string
	SuggestedUserID    shared.UserID
	SuggestedProfileID shared.ProfileID
	// Parental is the source's limits, Libraries the source's library
	// access resolved to Evey's (extras.go).
	Parental  Parental
	Libraries SourceLibraries
}

// MappingEntry sends one source user to one Evey profile.
type MappingEntry struct {
	SourceUserID   string
	SourceUserName string
	UserID         shared.UserID
	ProfileID      shared.ProfileID
}

// Record is one WatchRecord as the plugin sent it. LastPlayedAt is zero when
// the source does not know it.
type Record struct {
	SourceUserID  string
	Kind          string
	IDs           map[string]string
	ShowIDs       map[string]string
	Season        int
	Episode       int
	EpisodeEnd    int
	Title         string
	OriginalTitle string
	Year          int
	Played        bool
	PositionMs    int64
	DurationMs    int64
	PlayCount     int
	LastPlayedAt  time.Time
	SourceItemID  string
	// Files are the item's files on the source server, matched first.
	Files []SourceFile
	// Favorite and Rating (1 likes, -1 dislikes, 0 none) are the user's
	// marks on the item; a record may carry only them, unplayed.
	Favorite bool
	Rating   int
}

// Playlist is one playlist of a source user, its items in order. The items
// name media like records; their watch fields are not read.
type Playlist struct {
	SourceUserID string
	ID           string
	Name         string
	Items        []Record
}

// SourceFile is one file of a source item. RelativePath is relative to the
// root of its source library ("" when unknown); Size is 0 when unknown.
type SourceFile struct {
	Path         string
	RelativePath string
	Size         int64
}

// Counts is what a batch, or a whole run, did with its records.
type Counts struct {
	Received    int `json:"received"`
	Imported    int `json:"imported"`
	Unmatched   int `json:"unmatched"`
	SkippedUser int `json:"skipped_user"`
	Ignored     int `json:"ignored"`
}

func (c *Counts) add(o Counts) {
	c.Received += o.Received
	c.Imported += o.Imported
	c.Unmatched += o.Unmatched
	c.SkippedUser += o.SkippedUser
	c.Ignored += o.Ignored
}

// UnmatchedItem is a record no library holds, kept for the report.
type UnmatchedItem struct {
	SourceUserName string `json:"source_user_name"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Year           int    `json:"year"`
	Season         int    `json:"season,omitempty"`
	Episode        int    `json:"episode,omitempty"`
}

// DivergentItem is a record matched by its file to an Evey item whose
// provider ids disagree with the record's. The history went to the file's
// item; Evey's identification is left as it is.
type DivergentItem struct {
	MediaItemID string
	ItemTitle
	SourceTitle string
	SourceIDs   map[string]string // the record's ids, in the core's keys
	EveyIDs     map[string]string // the Evey item's ids
}

// SkippedUser counts the records of a source user that is not mapped.
type SkippedUser struct {
	SourceUserID   string `json:"source_user_id"`
	SourceUserName string `json:"source_user_name"`
	Records        int    `json:"records"`
}

// Report is the outcome of a run; the live status of a running one too.
type Report struct {
	StartedAt      time.Time       `json:"-"`
	FinishedAt     time.Time       `json:"-"`
	UsersTotal     int             `json:"users_total"`
	UsersDone      int             `json:"users_done"`
	Counts         Counts          `json:"counts"`
	UnmatchedItems []UnmatchedItem `json:"unmatched_items"`
	SkippedUsers   []SkippedUser   `json:"skipped_users"`
	Errors         []string        `json:"errors"`
	// An applied import's report also keeps what each included user got,
	// the rows written (two users on one profile and item write one), and
	// who applied it. A report stored before these existed has none.
	AppliedUsers  []AppliedUser `json:"applied_users,omitempty"`
	Written       int           `json:"written,omitempty"`
	AppliedBy     string        `json:"applied_by,omitempty"`
	AppliedByName string        `json:"applied_by_name,omitempty"`
}

// AppliedUser is what an apply wrote for one included source user: its watch
// states as the preview counted them, the matched rows that were already up
// to date, and the opt-in categories it wrote.
type AppliedUser struct {
	SourceUserName     string `json:"source_user_name"`
	UserName           string `json:"user_name,omitempty"`
	ProfileName        string `json:"profile_name,omitempty"`
	NewlyWatched       int    `json:"newly_watched,omitempty"`
	PositionsNew       int    `json:"positions_new,omitempty"`
	PositionsReplaced  int    `json:"positions_replaced,omitempty"`
	PlayCountsRaised   int    `json:"play_counts_raised,omitempty"`
	LastPlayedUpdated  int    `json:"last_played_updated,omitempty"`
	UpToDate           int    `json:"up_to_date,omitempty"`
	Languages          bool   `json:"languages,omitempty"`
	FavoritesAdded     int    `json:"favorites_added,omitempty"`
	RatingsSet         int    `json:"ratings_set,omitempty"`
	PlaylistsCreated   int    `json:"playlists_created,omitempty"`
	PlaylistsCompleted int    `json:"playlists_completed,omitempty"`
	Avatar             bool   `json:"avatar,omitempty"`
	Parental           bool   `json:"parental,omitempty"`
	LibraryAccess      bool   `json:"library_access,omitempty"`
}

// Phases of a plugin's import, as Status reports them.
const (
	PhaseIdle         = "idle"
	PhasePreviewing   = "previewing"
	PhasePreviewReady = "preview_ready"
	PhaseApplying     = "applying"
	PhaseApplied      = "applied"
)

// Status is where a plugin's import stands. Report is the running preview's
// progress, the ready preview's run, or the last applied import.
type Status struct {
	Report
	Running           bool
	NeverRun          bool
	CurrentSourceUser string
	Phase             string
	PreviewID         string
	PreviewExpiresAt  time.Time
}

// StateKey is one watch state: a profile on a media item.
type StateKey struct {
	ProfileID   shared.ProfileID
	MediaItemID string
}

// WatchState is a watch_progress row's values; Exists is false when the
// profile has no row on the item.
type WatchState struct {
	Exists       bool
	Completed    bool
	PositionMs   int64
	PlayCount    int
	LastPlayedAt time.Time
}

// StateRow is a state to write.
type StateRow struct {
	Key   StateKey
	State WatchState
}

// WatchStates reads and writes the Evey watch states of an import.
type WatchStates interface {
	// ReadStates returns the state of each key that has a row. forUpdate
	// locks those rows until the ambient transaction ends.
	ReadStates(ctx context.Context, keys []StateKey, forUpdate bool) (map[StateKey]WatchState, error)
	// WriteStates sets the rows to exactly the given values: updates are
	// rows that exist, inserts rows that do not. An insert meeting a row that
	// appeared meanwhile fails with ErrPreviewStale.
	WriteStates(ctx context.Context, updates, inserts []StateRow) error
}

// ItemTitle names a media item in a preview.
type ItemTitle struct {
	Kind        string // "movie" or "episode"
	Title       string
	SeriesTitle string
	Season      int
	Episode     int
}

// Changes of a preview item.
const (
	ChangeWatched          = "watched"
	ChangePositionNew      = "position_new"
	ChangePositionReplaced = "position_replaced"
	ChangePlayCount        = "play_count"
	// ChangeLastPlayed is a row whose only change is a newer last played
	// date.
	ChangeLastPlayed = "last_played"
)

// PreviewItem is one watch state the import would change.
type PreviewItem struct {
	MediaItemID string
	ItemTitle
	Change string
	Evey   WatchState
	Final  WatchState
}

// PreviewUser is what the import would do to one mapped source user's
// profile.
type PreviewUser struct {
	Entry       MappingEntry
	UserName    string
	ProfileName string
	Received    int
	Matched     int
	Unmatched   int
	Ignored     int
	// How the matched records were matched, and the file matches whose ids
	// disagree with the Evey item's (the file wins; listed for information).
	MatchedByFile      int
	MatchedByIDs       int
	MatchedByTitle     int
	DivergentIDs       int
	DivergentItems     []DivergentItem // capped
	DivergentTruncated bool
	Tally              Tally
	Items              []PreviewItem // capped
	ItemsTruncated     bool
	UnmatchedItems     []UnmatchedItem // capped
	UnmatchedTruncated bool
	// The source user's languages and the profile's when the preview ran;
	// LanguagesChange: applying the source's would change the profile's.
	SourceLanguages    Languages
	SourceSubtitleMode string
	ProfileLanguages   Languages
	LanguagesChange    bool
	// Extras is what the opt-in categories would do (extras.go).
	Extras UserExtras
}

// Tally counts the rows of a preview by what the import does to them.
type Tally struct {
	NewlyWatched      int
	AlreadyWatched    int
	PositionsNew      int
	PositionsReplaced int
	PositionsKept     int
	PlayCountsRaised  int
	LastPlayedUpdated int
	Changes           int
}

func (t *Tally) add(o Tally) {
	t.NewlyWatched += o.NewlyWatched
	t.AlreadyWatched += o.AlreadyWatched
	t.PositionsNew += o.PositionsNew
	t.PositionsReplaced += o.PositionsReplaced
	t.PositionsKept += o.PositionsKept
	t.PlayCountsRaised += o.PlayCountsRaised
	t.LastPlayedUpdated += o.LastPlayedUpdated
	t.Changes += o.Changes
}

// Preview is a ready import, waiting for the administrator's decision.
type Preview struct {
	ID           string
	PluginID     string
	SourceID     string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	Users        []PreviewUser
	SkippedUsers []SkippedUser
	Errors       []string
	Tally        Tally // all users
}

// ProviderID is one provider id probe, with the core's key ("tmdb", "imdb",
// "thetvdb").
type ProviderID struct {
	Key   string
	Value string
}

// TitleEntry is a movie or a series as the title fallback reads it.
type TitleEntry struct {
	ID            string
	Type          string // "movie" or "series"
	Title         string
	OriginalTitle string
	// ScanTitle is the title read from the file or folder name at scan time.
	// Metadata may rename an item (a provider picks another show); the other
	// server, without ids, usually still knows it by that name.
	ScanTitle string
	Year      int // 0 when unknown
}

// EpisodeRef is an episode of a series. Direct is an episode hanging under
// the series without a season row; Season is then 0 and meaningless.
type EpisodeRef struct {
	SeriesID string
	ID       string
	Season   int
	Episode  int
	Direct   bool
}

// FileEntry is one Evey file as the file match reads it. RelativePath is the
// file's path relative to the root of its library that contains it, "/"
// separated ("" when no root does). IDs are the item's provider ids, ShowIDs
// an episode's series ids, in the core's keys.
type FileEntry struct {
	MediaItemID  string
	Path         string // absolute, in Evey's file system
	RelativePath string
	Size         int64
	IDs          map[string]string
	ShowIDs      map[string]string
}

// Matcher reads the libraries for the matching.
type Matcher interface {
	// FindByProviderIDs answers, for each probe, every item of itemType
	// ("movie", "series", "episode") carrying that provider id.
	FindByProviderIDs(ctx context.Context, itemType string, probes []ProviderID) (map[ProviderID][]string, error)
	// TitleIndex lists every movie and series with its titles and year.
	TitleIndex(ctx context.Context) ([]TitleEntry, error)
	// EpisodesOf lists the numbered episodes of the series.
	EpisodesOf(ctx context.Context, seriesIDs []string) ([]EpisodeRef, error)
	// FileIndex lists every movie and episode file with its library
	// relative path, size and ids.
	FileIndex(ctx context.Context) ([]FileEntry, error)
	// ItemTitles names the items, for the preview; an unknown id is absent.
	ItemTitles(ctx context.Context, ids []string) (map[string]ItemTitle, error)
}

// MappingRepository stores the mapping, one per (plugin, source).
type MappingRepository interface {
	ListMapping(ctx context.Context, pluginID, sourceID string) ([]MappingEntry, error)
	// ReplaceMapping swaps the source's whole mapping in one transaction.
	ReplaceMapping(ctx context.Context, pluginID, sourceID string, entries []MappingEntry) error
}

// ReportRepository stores the last report of each (plugin, source).
type ReportRepository interface {
	SaveReport(ctx context.Context, pluginID, sourceID string, r Report) error
	// GetReport returns nil and no error when the source never ran.
	GetReport(ctx context.Context, pluginID, sourceID string) (*Report, error)
}

// SourceReader reads a plugin's source (the LAN grant repository).
type SourceReader interface {
	// Get returns shared.ErrNotFound when the plugin has no such source.
	Get(ctx context.Context, pluginID, sourceID string) (*plugin.LanDestination, error)
}
