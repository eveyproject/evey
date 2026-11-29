package historyimport

// service.go - the source users, the mapping and the preview run.
//
// A run is one source's of one plugin, in the background on the server's
// lifetime: one mapped source user after the other, the plugin asked to
// export that user ("history.export", with the source id) and sending its
// records meanwhile. Only while a run is active are the plugin's records for
// that source accepted, and one run is active per plugin at a time. The run
// ends in a preview (preview.go), held in memory per source; the report of an
// applied import is stored per source.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/bgtasks"
)

const (
	usersAskTimeout  = 60 * time.Second
	exportAskTimeout = 30 * time.Minute
	// MaxMappingEntries bounds a mapping: a source server has a household of
	// users, not thousands.
	MaxMappingEntries = 500
	maxSourceIDLength = 256
	// maxPluginSourceID bounds the id of a plugin's source (the LAN grant id).
	maxPluginSourceID = 64
	maxSourceUsers    = 1000
	maxErrorsKept     = 50
	maxErrorLength    = 500
	// bgTask is the name the run shows under in the background tasks.
	bgTask = "history_import"
)

// pluginWaker resumes a plugin the low-memory profile suspended.
type pluginWaker interface {
	EnsureStarted(ctx context.Context, pluginID string)
	Touch(pluginID string)
}

type pluginReader interface {
	GetByID(ctx context.Context, id string) (*plugin.Plugin, error)
}

type pluginAsker interface {
	Ask(ctx context.Context, pluginID, eventType string, payload map[string]any, timeout time.Duration) (plugin.Answer, error)
}

type userReader interface {
	GetByID(ctx context.Context, id shared.UserID) (*user.User, error)
}

type profileReader interface {
	GetByID(ctx context.Context, id shared.ProfileID) (*user.Profile, error)
}

// Deps are the service's collaborators. UnitOfWork and Waker may be nil.
type Deps struct {
	Plugins  pluginReader
	Runner   pluginAsker
	Users    userReader
	Profiles profileReader
	Mapping  MappingRepository
	Reports  ReportRepository
	// Sources reads the plugin's sources; nil accepts any non-empty source
	// id, with no server kind (tests).
	Sources    SourceReader
	Matcher    Matcher
	States     WatchStates
	UnitOfWork shared.TransactionalUnit
	Waker      pluginWaker
	// UserList and ProfileList suggest a mapping; nil: no suggestion.
	UserList    userLister
	ProfileList profileLister
	// Languages reads and writes the profiles' languages; nil: the import
	// offers no language change.
	Languages ProfileLanguages
	// Extras reads and writes favorites, ratings, playlists, parental limits
	// and library access, Avatars the profile pictures; nil: the import
	// offers none of them (no picture without Avatars).
	Extras  Extras
	Avatars AvatarFiles
}

// Service runs the watch history imports.
type Service struct {
	plugins     pluginReader
	runner      pluginAsker
	users       userReader
	profiles    profileReader
	mapping     MappingRepository
	reports     ReportRepository
	sources     SourceReader
	matcher     Matcher
	states      WatchStates
	uow         shared.TransactionalUnit
	waker       pluginWaker
	userList    userLister
	profileList profileLister
	languages   ProfileLanguages
	extras      Extras
	avatars     AvatarFiles
	parent      context.Context
	now         func() time.Time

	usersTimeout  time.Duration
	exportTimeout time.Duration

	mu       sync.Mutex
	runs     map[string]*run     // the active preview run of each plugin (one source)
	previews map[srcKey]*preview // the current preview of each source
	applying map[srcKey]bool     // an apply is writing
	failed   map[srcKey]*Status  // a run that ended without a preview, this process
}

// srcKey names one source of one plugin.
type srcKey struct{ plugin, source string }

// source is a plugin's source as a run tells the plugin about it.
type source struct {
	id   string
	kind string // "jellyfin", "plex"; empty: the plugin detects the server
}

// payload is what every event of the source carries, so the plugin knows
// which server to reach and how to talk to it.
func (src source) payload() map[string]any {
	return map[string]any{"source_id": src.id, "server_kind": src.kind}
}

// run is one active preview run.
type run struct {
	src source
	// forgotten: the source was revoked during the run; its records are
	// refused and its preview is not kept. Guarded by Service.mu.
	forgotten bool
	byUser    map[string]MappingEntry
	cache     *matchCache
	ingestMu  sync.Mutex
	// users is guarded by ingestMu.
	users map[string]*userAcc
	// sources is the source users as the run read them when it started,
	// by id; only the run's goroutine touches it.
	sources map[string]SourceUser
	// status, skipped and closed are guarded by Service.mu.
	status  *Status
	skipped map[string]int // source user id -> index in status.SkippedUsers
	closed  bool           // the run is computing its preview
}

// NewService builds the service; parent is the server's lifetime, which ends
// a run at shutdown.
func NewService(parent context.Context, d Deps) *Service {
	bgtasks.Register(bgTask)
	return &Service{
		plugins: d.Plugins, runner: d.Runner, users: d.Users, profiles: d.Profiles,
		mapping: d.Mapping, reports: d.Reports, sources: d.Sources, matcher: d.Matcher, states: d.States,
		uow: d.UnitOfWork, waker: d.Waker, parent: parent, now: time.Now,
		userList: d.UserList, profileList: d.ProfileList, languages: d.Languages,
		extras: d.Extras, avatars: d.Avatars,
		usersTimeout: usersAskTimeout, exportTimeout: exportAskTimeout,
		runs: map[string]*run{}, previews: map[srcKey]*preview{},
		applying: map[srcKey]bool{}, failed: map[srcKey]*Status{},
	}
}

// SetWaker sets the low-memory profile's waker after construction. Wire-time
// only.
func (s *Service) SetWaker(w pluginWaker) { s.waker = w }

// importPlugin returns the plugin when it holds the permission.
func (s *Service) importPlugin(ctx context.Context, pluginID string) (*plugin.Plugin, error) {
	p, err := s.plugins.GetByID(ctx, pluginID)
	if errors.Is(err, shared.ErrNotFound) || (err == nil && p == nil) {
		return nil, ErrPluginNotFound
	}
	if err != nil {
		return nil, err
	}
	if !slices.Contains(p.Permissions, Permission) {
		return nil, ErrNotImportPlugin
	}
	return p, nil
}

// source checks the plugin holds the source and reads its server kind.
func (s *Service) source(ctx context.Context, pluginID, sourceID string) (source, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return source{}, ErrSourceRequired
	}
	if len(sourceID) > maxPluginSourceID {
		return source{}, ErrSourceNotFound
	}
	if s.sources == nil {
		return source{id: sourceID}, nil
	}
	d, err := s.sources.Get(ctx, pluginID, sourceID)
	if errors.Is(err, shared.ErrNotFound) || (err == nil && d == nil) {
		return source{}, ErrSourceNotFound
	}
	if err != nil {
		return source{}, err
	}
	return source{id: d.SourceID, kind: d.ServerKind}, nil
}

// importSource is importPlugin and source together.
func (s *Service) importSource(ctx context.Context, pluginID, sourceID string) (source, error) {
	if _, err := s.importPlugin(ctx, pluginID); err != nil {
		return source{}, err
	}
	return s.source(ctx, pluginID, sourceID)
}

// runningPlugin is importPlugin for a plugin that must answer events.
func (s *Service) runningPlugin(ctx context.Context, pluginID string) (*plugin.Plugin, error) {
	p, err := s.importPlugin(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	if s.waker != nil {
		s.waker.EnsureStarted(ctx, p.ID)
		s.waker.Touch(p.ID)
		if fresh, err := s.plugins.GetByID(ctx, pluginID); err == nil && fresh != nil {
			p = fresh
		}
	}
	if !p.Enabled || p.Status != plugin.Running {
		return nil, ErrPluginNotRunning
	}
	return p, nil
}

// ListSourceUsers asks the plugin for the users of one of its source servers.
func (s *Service) ListSourceUsers(ctx context.Context, pluginID, sourceID string) ([]SourceUser, error) {
	if _, err := s.runningPlugin(ctx, pluginID); err != nil {
		return nil, err
	}
	src, err := s.source(ctx, pluginID, sourceID)
	if err != nil {
		return nil, err
	}
	users, err := s.askSourceUsers(ctx, pluginID, src)
	if err != nil {
		return nil, err
	}
	s.suggest(ctx, users)
	return users, nil
}

// askSourceUsers asks the plugin for its source users, checked and
// normalized.
func (s *Service) askSourceUsers(ctx context.Context, pluginID string, src source) ([]SourceUser, error) {
	result, err := s.runner.Ask(ctx, pluginID, UsersEvent, src.payload(), s.usersTimeout)
	if err != nil {
		return nil, &PluginError{Message: clip(err.Error())}
	}
	if !result.Handled {
		return nil, &PluginError{Message: "the plugin did not answer " + UsersEvent}
	}
	raw, msg := historyUsers(result)
	if msg != "" {
		return nil, &PluginError{Message: clip(msg)}
	}
	users := make([]SourceUser, 0, min(len(raw), maxSourceUsers))
	seen := map[string]bool{}
	for _, hu := range raw {
		id := strings.TrimSpace(hu.ID)
		if id == "" || len(id) > maxSourceIDLength || seen[id] {
			continue
		}
		seen[id] = true
		users = append(users, sourceUser(ctx, pluginID, hu))
		if len(users) == maxSourceUsers {
			break
		}
	}
	if err := s.resolveLibraries(ctx, users); err != nil {
		// The libraries stay unresolved: no access change is offered.
		slog.WarnContext(ctx, "history import: resolve the source libraries", slog.String("plugin", pluginID), slog.Any("err", err))
		for i := range users {
			users[i].Libraries.Known = users[i].Libraries.All
		}
	}
	return users, nil
}

// readSources is the source users a run keeps for its preview's languages.
// A failure only leaves them out: the history is what the run is for.
func (s *Service) readSources(ctx context.Context, pluginID string, src source) map[string]SourceUser {
	if s.waker != nil {
		s.waker.EnsureStarted(ctx, pluginID)
		s.waker.Touch(pluginID)
	}
	users, err := s.askSourceUsers(ctx, pluginID, src)
	if err != nil {
		slog.WarnContext(ctx, "history import: the source users could not be read, the preview shows no languages",
			slog.String("plugin", pluginID), slog.Any("err", err))
		return nil
	}
	out := make(map[string]SourceUser, len(users))
	for _, u := range users {
		out[u.ID] = u
	}
	return out
}

// historyUsers reads the answer to UsersEvent: the typed history_users,
// else the JSON {"users": [{"id", "name"}], "error"}.
func historyUsers(a plugin.Answer) ([]plugin.HistoryUser, string) {
	if a.HistoryUsers != nil {
		return a.HistoryUsers.Users, strings.TrimSpace(a.HistoryUsers.Error)
	}
	if msg := answerString(a.JSON, "error"); msg != "" {
		return nil, msg
	}
	raw, _ := a.JSON["users"].([]any)
	users := make([]plugin.HistoryUser, 0, min(len(raw), maxSourceUsers))
	for _, v := range raw {
		if m, ok := v.(map[string]any); ok {
			users = append(users, plugin.HistoryUser{ID: answerString(m, "id"), Name: answerString(m, "name")})
		}
	}
	return users, ""
}

// Mapping is the source's stored mapping.
func (s *Service) Mapping(ctx context.Context, pluginID, sourceID string) ([]MappingEntry, error) {
	src, err := s.importSource(ctx, pluginID, sourceID)
	if err != nil {
		return nil, err
	}
	return s.mapping.ListMapping(ctx, pluginID, src.id)
}

// SetMapping validates and replaces the source's whole mapping.
func (s *Service) SetMapping(ctx context.Context, pluginID, sourceID string, entries []MappingEntry) ([]MappingEntry, error) {
	src, err := s.importSource(ctx, pluginID, sourceID)
	if err != nil {
		return nil, err
	}
	if len(entries) > MaxMappingEntries {
		return nil, &MappingError{Reason: MappingTooLarge, Value: fmt.Sprint(MaxMappingEntries)}
	}
	clean := make([]MappingEntry, 0, len(entries))
	seen := map[string]bool{}
	users := map[shared.UserID]bool{}
	for _, e := range entries {
		e.SourceUserID = strings.TrimSpace(e.SourceUserID)
		e.SourceUserName = strings.TrimSpace(e.SourceUserName)
		if e.SourceUserID == "" || len(e.SourceUserID) > maxSourceIDLength {
			return nil, &MappingError{Reason: MappingSourceRequired, Value: e.SourceUserName}
		}
		e.SourceUserName = truncate(e.SourceUserName, maxSourceIDLength)
		if seen[e.SourceUserID] {
			return nil, &MappingError{Reason: MappingDuplicate, Value: e.SourceUserID}
		}
		seen[e.SourceUserID] = true
		if !users[e.UserID] {
			u, err := s.users.GetByID(ctx, e.UserID)
			if errors.Is(err, shared.ErrNotFound) || (err == nil && u == nil) || e.UserID == "" {
				return nil, &MappingError{Reason: MappingUserNotFound, Value: string(e.UserID)}
			}
			if err != nil {
				return nil, err
			}
			users[e.UserID] = true
		}
		p, err := s.profiles.GetByID(ctx, e.ProfileID)
		if errors.Is(err, shared.ErrNotFound) || (err == nil && (p == nil || p.UserID != e.UserID)) || e.ProfileID == "" {
			return nil, &MappingError{Reason: MappingProfileMismatch, Value: string(e.ProfileID)}
		}
		if err != nil {
			return nil, err
		}
		clean = append(clean, e)
	}
	if err := s.mapping.ReplaceMapping(ctx, pluginID, src.id, clean); err != nil {
		return nil, err
	}
	return clean, nil
}

// StartPreview begins the source's preview run in the background. It drops
// the source's current preview: a new one replaces it. One run per plugin at
// a time, whatever its source.
func (s *Service) StartPreview(ctx context.Context, pluginID, sourceID, startedBy string) (Status, error) {
	if _, err := s.runningPlugin(ctx, pluginID); err != nil {
		return Status{}, err
	}
	src, err := s.source(ctx, pluginID, sourceID)
	if err != nil {
		return Status{}, err
	}
	entries, err := s.mapping.ListMapping(ctx, pluginID, src.id)
	if err != nil {
		return Status{}, err
	}
	if len(entries) == 0 {
		return Status{}, ErrEmptyMapping
	}
	rn := &run{
		src:     src,
		byUser:  make(map[string]MappingEntry, len(entries)),
		cache:   newMatchCache(),
		users:   map[string]*userAcc{},
		skipped: map[string]int{},
		status: &Status{
			Running:    true,
			Phase:      PhasePreviewing,
			StartedAt:  s.now().UTC(),
			UsersTotal: len(entries),
		},
	}
	for _, e := range entries {
		rn.byUser[e.SourceUserID] = e
	}
	key := srcKey{pluginID, src.id}
	s.mu.Lock()
	if s.runs[pluginID] != nil || s.applying[key] {
		s.mu.Unlock()
		return Status{}, ErrImportRunning
	}
	s.runs[pluginID] = rn
	delete(s.previews, key)
	delete(s.failed, key)
	st := copyStatus(rn.status)
	s.mu.Unlock()
	slog.InfoContext(ctx, "history import preview started", slog.String("plugin", pluginID), slog.String("source", src.id),
		slog.String("started_by", startedBy), slog.Int("users", len(entries)))
	go s.execute(pluginID, rn, entries)
	return st, nil
}

// execute exports each mapped user in turn, then computes the preview.
func (s *Service) execute(pluginID string, rn *run, entries []MappingEntry) {
	ctx := s.parent
	bgtasks.Queue(bgTask, len(entries))
	rn.sources = s.readSources(ctx, pluginID, rn.src)
	for _, e := range entries {
		if ctx.Err() != nil {
			s.addError(rn, "", "the server stopped during the import")
			break
		}
		name := e.SourceUserName
		if name == "" {
			name = e.SourceUserID
		}
		s.mu.Lock()
		rn.status.CurrentSourceUser = name
		s.mu.Unlock()
		taskCtx, done := bgtasks.BeginCtx(ctx, bgTask, pluginID+": "+name)
		s.exportUser(taskCtx, pluginID, rn, e, name)
		done()
		s.mu.Lock()
		rn.status.UsersDone++
		s.mu.Unlock()
	}
	// Closed first, then the batch in flight drained: the preview holds every
	// batch the run accepted and none after.
	s.mu.Lock()
	rn.closed = true
	rn.status.CurrentSourceUser = ""
	s.mu.Unlock()
	rn.ingestMu.Lock()
	rn.ingestMu.Unlock() //nolint:staticcheck // SA2001: only waits for the batch in flight
	pv, buildErr := s.buildPreview(ctx, pluginID, rn, entries)

	key := srcKey{pluginID, rn.src.id}
	s.mu.Lock()
	delete(s.runs, pluginID)
	rn.status.Running = false
	rn.status.FinishedAt = s.now().UTC()
	switch {
	case rn.forgotten:
		// The source was revoked meanwhile: nothing of it is kept.
		pv = nil
	case buildErr != nil:
		slog.WarnContext(ctx, "history import: build preview", slog.String("plugin", pluginID), slog.Any("err", buildErr))
		if len(rn.status.Errors) < maxErrorsKept {
			rn.status.Errors = append(rn.status.Errors, "the preview could not be computed")
		}
		final := copyStatus(rn.status)
		final.Phase = PhaseIdle
		s.failed[key] = &final
	default:
		pv.status = copyStatus(rn.status)
		s.previews[key] = pv
	}
	final := copyStatus(rn.status)
	s.mu.Unlock()
	if pv != nil {
		// Frees the rows of a preview nobody applied; the expiry itself is
		// judged on the service's clock.
		time.AfterFunc(time.Until(pv.ExpiresAt)+time.Minute, func() { s.dropExpired(key, pv.ID) })
	}
	slog.InfoContext(ctx, "history import preview finished", slog.String("plugin", pluginID), slog.String("source", rn.src.id),
		slog.Int("received", final.Counts.Received), slog.Int("matched", final.Counts.Imported),
		slog.Int("unmatched", final.Counts.Unmatched), slog.Int("errors", len(final.Errors)))
}

// exportUser asks the plugin to export one user; a failure is recorded and
// the run goes on with the next user.
func (s *Service) exportUser(ctx context.Context, pluginID string, rn *run, e MappingEntry, name string) {
	if s.waker != nil {
		s.waker.EnsureStarted(ctx, pluginID)
		s.waker.Touch(pluginID)
	}
	payload := rn.src.payload()
	payload["source_user_id"], payload["source_user_name"] = e.SourceUserID, e.SourceUserName
	result, err := s.runner.Ask(ctx, pluginID, ExportEvent, payload, s.exportTimeout)
	switch {
	case err != nil:
		s.addError(rn, name, err.Error())
	case !result.Handled:
		s.addError(rn, name, "the plugin did not answer "+ExportEvent)
	case result.HistoryExport != nil:
		if msg := strings.TrimSpace(result.HistoryExport.Error); msg != "" {
			s.addError(rn, name, msg)
		}
	default:
		if msg := answerString(result.JSON, "error"); msg != "" {
			s.addError(rn, name, msg)
		}
	}
}

func (s *Service) addError(rn *run, name, msg string) {
	line := clip(msg)
	if name != "" {
		line = name + ": " + line
	}
	s.mu.Lock()
	if len(rn.status.Errors) < maxErrorsKept {
		rn.status.Errors = append(rn.status.Errors, line)
	}
	s.mu.Unlock()
}

// recordBatch adds a batch's outcome to its run.
func (s *Service) recordBatch(rn *run, c Counts, unmatched []UnmatchedItem, skipped map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := rn.status
	st.Counts.add(c)
	for _, u := range unmatched {
		if len(st.UnmatchedItems) >= maxUnmatchedKept {
			break
		}
		st.UnmatchedItems = append(st.UnmatchedItems, u)
	}
	ids := make([]string, 0, len(skipped))
	for sid := range skipped {
		ids = append(ids, sid)
	}
	slices.Sort(ids)
	for _, sid := range ids {
		if i, ok := rn.skipped[sid]; ok {
			st.SkippedUsers[i].Records += skipped[sid]
			continue
		}
		if len(st.SkippedUsers) >= maxSkippedUsersKept {
			continue
		}
		rn.skipped[sid] = len(st.SkippedUsers)
		st.SkippedUsers = append(st.SkippedUsers, SkippedUser{SourceUserID: sid, Records: skipped[sid]})
	}
}

// Status is the source's running preview, else its ready preview, else a run
// that failed to build one, else its last applied import, else NeverRun.
func (s *Service) Status(ctx context.Context, pluginID, sourceID string) (Status, error) {
	src, err := s.source(ctx, pluginID, sourceID)
	if err != nil {
		return Status{}, err
	}
	key := srcKey{pluginID, src.id}
	s.mu.Lock()
	if rn := s.runs[pluginID]; rn != nil && rn.src.id == src.id {
		st := copyStatus(rn.status)
		s.mu.Unlock()
		return st, nil
	}
	if pv := s.currentPreview(key); pv != nil {
		st := copyStatus(&pv.status)
		st.Phase = PhasePreviewReady
		if s.applying[key] {
			st.Phase = PhaseApplying
		}
		st.PreviewID, st.PreviewExpiresAt = pv.ID, pv.ExpiresAt
		s.mu.Unlock()
		return st, nil
	}
	if f := s.failed[key]; f != nil {
		st := copyStatus(f)
		s.mu.Unlock()
		return st, nil
	}
	s.mu.Unlock()
	rep, err := s.reports.GetReport(ctx, pluginID, src.id)
	if err != nil {
		return Status{}, err
	}
	if rep == nil {
		return Status{NeverRun: true, Phase: PhaseIdle}, nil
	}
	return Status{Report: *rep, Phase: PhaseApplied}, nil
}

// Active says whether a run of the plugin accepts records.
func (s *Service) Active(pluginID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rn := s.runs[pluginID]
	return rn != nil && !rn.closed && !rn.forgotten
}

// ForgetSource drops what the service keeps in memory of a revoked source:
// its preview, its failed run, and a running preview's records from now on.
// The stored mapping and report went with the source's row.
func (s *Service) ForgetSource(pluginID, sourceID string) {
	key := srcKey{pluginID, sourceID}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.previews, key)
	delete(s.failed, key)
	if rn := s.runs[pluginID]; rn != nil && rn.src.id == sourceID {
		rn.forgotten = true
	}
}

func copyStatus(st *Status) Status {
	out := *st
	out.UnmatchedItems = slices.Clone(st.UnmatchedItems)
	out.SkippedUsers = slices.Clone(st.SkippedUsers)
	out.Errors = slices.Clone(st.Errors)
	return out
}

// answerString reads a string field of a plugin's answer, trimmed; anything
// else is "".
func answerString(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// clip shortens a plugin's message for the report.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxErrorLength {
		return s
	}
	return truncate(s, maxErrorLength) + "..."
}

// truncate cuts s to at most n bytes on a character boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
