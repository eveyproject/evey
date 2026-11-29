package historyimport

// preview.go - the preview a run ends in, and its apply.
//
// The preview keeps, for every row it would write, the Evey state it saw and
// the state it would leave. The apply re-reads those rows locked, in the
// transaction that writes them, and refuses the whole import when one of them
// moved: what the administrator approved is what gets written, or nothing.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
)

const (
	// PreviewTTL is how long a preview can be applied.
	PreviewTTL = time.Hour
	// maxPreviewItems is how many changes a preview user lists.
	maxPreviewItems = 500
)

// preview is a Preview with what the apply needs.
type preview struct {
	Preview
	status  Status
	mapping map[string]MappingEntry // source user id -> the entry it was built with
	rows    map[string][]previewRow // source user id -> the rows to write
	extras  map[string]*extrasPlan  // source user id -> the opt-in writes
	// unchanged is, by source user id, the matched rows already up to date.
	unchanged map[string]int
}

// previewRow is one row the import would write.
type previewRow struct {
	key   StateKey
	evey  WatchState
	imp   WatchState
	final WatchState
}

// changeRank orders a user's items: the replaced positions first, the ones
// the administrator most wants to see.
var changeRank = map[string]int{ChangePositionReplaced: 0, ChangeWatched: 1, ChangePositionNew: 2, ChangePlayCount: 3, ChangeLastPlayed: 4}

// buildPreview reads the Evey state of every staged row and resolves it.
func (s *Service) buildPreview(ctx context.Context, pluginID string, rn *run, entries []MappingEntry) (*preview, error) {
	var keys []StateKey
	seen := map[StateKey]bool{}
	for _, acc := range rn.users {
		for _, k := range acc.order {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	evey := map[StateKey]WatchState{}
	if len(keys) > 0 {
		var err error
		if evey, err = s.states.ReadStates(ctx, keys, false); err != nil {
			return nil, fmt.Errorf("historyimport: read watch states: %w", err)
		}
	}
	now := s.now().UTC()
	pv := &preview{
		ID: id.New("hip-"), PluginID: pluginID, SourceID: rn.src.id,
		CreatedAt: now, ExpiresAt: now.Add(PreviewTTL),
		mapping: make(map[string]MappingEntry, len(entries)),
		rows:    map[string][]previewRow{},
		extras:  map[string]*extrasPlan{},

		unchanged: map[string]int{},
	}
	libNames, err := s.libraryNames(ctx)
	if err != nil {
		return nil, err
	}
	var titleIDs []string
	for _, e := range entries {
		pv.mapping[e.SourceUserID] = e
		u := PreviewUser{Entry: e}
		if usr, err := s.users.GetByID(ctx, e.UserID); err == nil && usr != nil {
			u.UserName = usr.Username
		}
		if p, err := s.profiles.GetByID(ctx, e.ProfileID); err == nil && p != nil {
			u.ProfileName = p.Name
		}
		if err := s.previewLanguages(ctx, rn, &u); err != nil {
			return nil, err
		}
		plan, err := s.previewExtras(ctx, rn, &u, libNames)
		if err != nil {
			return nil, err
		}
		if plan != nil {
			pv.extras[e.SourceUserID] = plan
		}
		if acc := rn.users[e.SourceUserID]; acc != nil {
			u.Received, u.Matched, u.Unmatched, u.Ignored = acc.received, acc.matched, acc.unmatched, acc.ignored
			u.UnmatchedItems, u.UnmatchedTruncated = acc.unmatchedItems, acc.unmatchedTruncated
			u.MatchedByFile, u.MatchedByIDs, u.MatchedByTitle = acc.byFile, acc.byIDs, acc.byTitle
			u.DivergentIDs = acc.divergent
			u.DivergentItems, u.DivergentTruncated = slices.Clone(acc.divergentItems), acc.divergentTruncated
			for _, k := range acc.order {
				imp := acc.rows[k]
				ev := evey[k]
				final, write := Resolve(ev, imp)
				t, change := tally(ev, imp, final, write)
				u.Tally.add(t)
				if !write {
					pv.unchanged[e.SourceUserID]++
					continue
				}
				pv.rows[e.SourceUserID] = append(pv.rows[e.SourceUserID], previewRow{key: k, evey: ev, imp: imp, final: final})
				u.Items = append(u.Items, PreviewItem{MediaItemID: k.MediaItemID, Change: change, Evey: ev, Final: final})
			}
		}
		slices.SortStableFunc(u.Items, func(a, b PreviewItem) int { return changeRank[a.Change] - changeRank[b.Change] })
		if len(u.Items) > maxPreviewItems {
			u.Items, u.ItemsTruncated = u.Items[:maxPreviewItems], true
		}
		for _, it := range u.Items {
			titleIDs = append(titleIDs, it.MediaItemID)
		}
		for _, it := range u.DivergentItems {
			titleIDs = append(titleIDs, it.MediaItemID)
		}
		pv.Tally.add(u.Tally)
		pv.Users = append(pv.Users, u)
	}
	if len(titleIDs) > 0 {
		slices.Sort(titleIDs)
		titles, err := s.matcher.ItemTitles(ctx, slices.Compact(titleIDs))
		if err != nil {
			return nil, fmt.Errorf("historyimport: item titles: %w", err)
		}
		for i := range pv.Users {
			items := pv.Users[i].Items
			for j := range items {
				items[j].ItemTitle = titles[items[j].MediaItemID]
			}
			slices.SortStableFunc(items, compareItems)
			div := pv.Users[i].DivergentItems
			for j := range div {
				div[j].ItemTitle = titles[div[j].MediaItemID]
			}
		}
	}
	conflicts := libraryConflicts(pv.Users, pv.extras)
	s.mu.Lock()
	pv.SkippedUsers = slices.Clone(rn.status.SkippedUsers)
	pv.Errors = append(slices.Clone(rn.status.Errors), conflicts...)
	s.mu.Unlock()
	return pv, nil
}

// libraryNames is the Evey libraries' names by id, for the preview.
func (s *Service) libraryNames(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if s.extras == nil {
		return out, nil
	}
	libs, err := s.extras.Libraries(ctx)
	if err != nil {
		return nil, fmt.Errorf("historyimport: list libraries: %w", err)
	}
	for _, l := range libs {
		out[l.ID] = l.Name
	}
	return out, nil
}

// previewLanguages fills a preview user's languages: the source user's, as
// the run read them, and the profile's, read the way the apply checks them.
func (s *Service) previewLanguages(ctx context.Context, rn *run, u *PreviewUser) error {
	src, ok := rn.sources[u.Entry.SourceUserID]
	if !ok {
		return nil
	}
	u.SourceLanguages = Languages{Audio: src.AudioLanguage, Subtitle: src.SubtitleLanguage}
	u.SourceSubtitleMode = src.SubtitleMode
	if s.languages == nil {
		return nil
	}
	cur, err := s.languages.ReadLanguages(ctx, u.Entry.ProfileID, false)
	if errors.Is(err, shared.ErrNotFound) {
		// The apply refuses a profile that is gone (checkMapping).
		return nil
	}
	if err != nil {
		return fmt.Errorf("historyimport: read profile languages: %w", err)
	}
	u.ProfileLanguages = cur
	u.LanguagesChange = languagesChange(u.SourceLanguages, cur)
	return nil
}

// compareItems keeps the change order, then reads like a library: series,
// season, episode, title.
func compareItems(a, b PreviewItem) int {
	return cmp.Or(
		changeRank[a.Change]-changeRank[b.Change],
		cmp.Compare(a.SeriesTitle, b.SeriesTitle),
		cmp.Compare(a.Season, b.Season),
		cmp.Compare(a.Episode, b.Episode),
		cmp.Compare(a.Title, b.Title),
		cmp.Compare(a.MediaItemID, b.MediaItemID),
	)
}

// currentPreview is the source's preview while it can be applied. Caller
// holds s.mu.
func (s *Service) currentPreview(key srcKey) *preview {
	pv := s.previews[key]
	if pv == nil || !s.now().Before(pv.ExpiresAt) {
		return nil
	}
	return pv
}

// dropExpired frees an expired preview's rows, keeping what tells "expired"
// from "missing".
func (s *Service) dropExpired(key srcKey, previewID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pv := s.previews[key]; pv != nil && pv.ID == previewID && !s.applying[key] && !s.now().Before(pv.ExpiresAt) {
		s.previews[key] = &preview{ID: pv.ID, PluginID: key.plugin, SourceID: key.source, CreatedAt: pv.CreatedAt, ExpiresAt: pv.ExpiresAt}
	}
}

// GetPreview is the source's current preview; nil when there is none or it
// expired.
func (s *Service) GetPreview(ctx context.Context, pluginID, sourceID string) (*Preview, error) {
	src, err := s.importSource(ctx, pluginID, sourceID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pv := s.currentPreview(srcKey{pluginID, src.id})
	if pv == nil {
		return nil, nil
	}
	out := pv.Preview
	out.Users = slices.Clone(pv.Users)
	out.SkippedUsers = slices.Clone(pv.SkippedUsers)
	out.Errors = slices.Clone(pv.Errors)
	return &out, nil
}

// DiscardPreview drops the source's preview, if any.
func (s *Service) DiscardPreview(ctx context.Context, pluginID, sourceID string) error {
	src, err := s.importSource(ctx, pluginID, sourceID)
	if err != nil {
		return err
	}
	key := srcKey{pluginID, src.id}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applying[key] {
		return ErrImportRunning
	}
	delete(s.previews, key)
	delete(s.failed, key)
	return nil
}

// Apply is ApplyChoices without opt-in categories.
func (s *Service) Apply(ctx context.Context, pluginID, sourceID, previewID string, excluded, languages []string, appliedBy string) (Status, error) {
	return s.ApplyChoices(ctx, pluginID, sourceID, previewID, excluded, languages, nil, appliedBy)
}

// ApplyChoices writes the preview, minus the excluded source users, exactly
// as it was shown, the languages of the source users listed in languages to
// their profile, and the opt-in categories of choices. The preview is
// consumed on success and the report stored.
func (s *Service) ApplyChoices(ctx context.Context, pluginID, sourceID, previewID string, excluded, languages []string, choices []UserChoice, appliedBy string) (Status, error) {
	src, srcErr := s.importSource(ctx, pluginID, sourceID)
	if srcErr != nil {
		return Status{}, srcErr
	}
	key := srcKey{pluginID, src.id}
	s.mu.Lock()
	// A run of another source of the plugin does not touch this preview.
	if rn := s.runs[pluginID]; (rn != nil && rn.src.id == src.id) || s.applying[key] {
		s.mu.Unlock()
		return Status{}, ErrImportRunning
	}
	pv := s.previews[key]
	switch {
	case pv == nil || previewID == "" || pv.ID != previewID:
		s.mu.Unlock()
		return Status{}, ErrPreviewMissing
	case !s.now().Before(pv.ExpiresAt):
		s.mu.Unlock()
		return Status{}, ErrPreviewExpired
	}
	s.applying[key] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.applying, key)
		s.mu.Unlock()
	}()

	skip := map[string]bool{}
	for _, sid := range excluded {
		skip[sid] = true
	}
	var included []PreviewUser
	for _, u := range pv.Users {
		if !skip[u.Entry.SourceUserID] {
			included = append(included, u)
		}
	}
	langWrites, lwErr := languageWrites(included, languages)
	if lwErr != nil {
		return Status{}, lwErr
	}
	extra, chErr := gatherExtras(pv, included, choices)
	if chErr != nil {
		return Status{}, chErr
	}
	if err := s.checkMapping(ctx, key, pv, included); err != nil {
		return Status{}, err
	}
	updates, inserts, expected := applyRows(pv, included)
	rep := appliedReport(pv, included, langWrites, extra, s.now().UTC())
	rep.Written = len(updates) + len(inserts)
	rep.AppliedBy = appliedBy
	if usr, err := s.users.GetByID(ctx, shared.UserID(appliedBy)); appliedBy != "" && err == nil && usr != nil {
		rep.AppliedByName = usr.Username
	}
	if s.avatars == nil {
		// No picture store: writeExtras writes none.
		for i := range rep.AppliedUsers {
			rep.AppliedUsers[i].Avatar = false
		}
	}
	var stored, replaced []string
	write := func(ctx context.Context) error {
		if err := s.lockLanguages(ctx, langWrites); err != nil {
			return err
		}
		if !extra.empty() {
			if err := s.lockExtras(ctx, extra); err != nil {
				return err
			}
		}
		if len(expected) > 0 {
			keys := make([]StateKey, 0, len(expected))
			for k := range expected {
				keys = append(keys, k)
			}
			cur, err := s.states.ReadStates(ctx, keys, true)
			if err != nil {
				return err
			}
			for k, want := range expected {
				if !sameState(cur[k], want) {
					return ErrPreviewStale
				}
			}
			if err := s.states.WriteStates(ctx, updates, inserts); err != nil {
				return err
			}
		}
		for _, w := range langWrites {
			if err := s.languages.WriteLanguages(ctx, w.profile, w.write); err != nil {
				if errors.Is(err, shared.ErrNotFound) {
					return ErrPreviewStale
				}
				return err
			}
		}
		if !extra.empty() {
			var err error
			stored, replaced, err = s.writeExtras(ctx, extra)
			if err != nil {
				return err
			}
		}
		return s.reports.SaveReport(ctx, pluginID, src.id, rep)
	}
	var err error
	if s.uow != nil {
		err = s.uow.Do(ctx, write)
	} else {
		err = write(ctx)
	}
	// A picture is a file beside the transaction: the new one goes when it
	// rolled back, the one it replaced once it committed.
	if s.avatars != nil {
		drop := replaced
		if err != nil {
			drop = stored
		}
		for _, p := range drop {
			s.avatars.Remove(p)
		}
	}
	if err != nil {
		if errors.Is(err, ErrPreviewStale) {
			return Status{}, ErrPreviewStale
		}
		return Status{}, fmt.Errorf("historyimport: apply: %w", err)
	}
	s.mu.Lock()
	if s.previews[key] == pv {
		delete(s.previews, key)
	}
	s.mu.Unlock()
	slog.InfoContext(ctx, "history import applied", slog.String("plugin", pluginID), slog.String("source", src.id),
		slog.String("applied_by", appliedBy), slog.Int("users", len(included)),
		slog.Int("excluded", len(pv.Users)-len(included)), slog.Int("rows", len(updates)+len(inserts)),
		slog.Int("profiles_languages", len(langWrites)), slog.Int("favorites", len(extra.favorites)),
		slog.Int("ratings", len(extra.ratings)), slog.Int("playlists", len(extra.playlists)),
		slog.Int("profiles_extras", len(extra.profiles)), slog.Int("users_library_access", len(extra.libraries)))
	return Status{Report: rep, Phase: PhaseApplied}, nil
}

// languageWrite is the languages an apply writes to one profile, and the
// profile's languages the preview saw.
type languageWrite struct {
	profile shared.ProfileID
	saw     Languages
	write   Languages
	users   []string // the source users whose languages these are
}

// languageWrites is the language writes of the listed source users, by
// profile in id order (the order the rows are locked in). A listed user that
// is not included or has no language change refuses the apply, as do two
// listed users writing different languages to one profile.
func languageWrites(included []PreviewUser, listed []string) ([]languageWrite, error) {
	if len(listed) == 0 {
		return nil, nil
	}
	byID := make(map[string]*PreviewUser, len(included))
	for i := range included {
		byID[included[i].Entry.SourceUserID] = &included[i]
	}
	byProfile := map[shared.ProfileID]*languageWrite{}
	seen := map[string]bool{}
	for _, sid := range listed {
		if seen[sid] {
			continue
		}
		seen[sid] = true
		u := byID[sid]
		if u == nil || !u.LanguagesChange {
			return nil, &LanguagesError{SourceUserID: sid}
		}
		w := byProfile[u.Entry.ProfileID]
		if w == nil {
			byProfile[u.Entry.ProfileID] = &languageWrite{profile: u.Entry.ProfileID, saw: u.ProfileLanguages, write: u.SourceLanguages, users: []string{sid}}
			continue
		}
		merged, ok := mergeLanguages(w.write, u.SourceLanguages)
		if !ok || w.saw != u.ProfileLanguages {
			return nil, &LanguagesError{SourceUserID: sid}
		}
		w.write = merged
		w.users = append(w.users, sid)
	}
	out := make([]languageWrite, 0, len(byProfile))
	for _, w := range byProfile {
		out = append(out, *w)
	}
	slices.SortFunc(out, func(a, b languageWrite) int { return cmp.Compare(a.profile, b.profile) })
	return out, nil
}

// mergeLanguages joins two users' languages for one profile; false when they
// name different ones.
func mergeLanguages(a, b Languages) (Languages, bool) {
	pick := func(x, y string) (string, bool) {
		if x == "" || y == "" || x == y {
			return cmp.Or(x, y), true
		}
		return "", false
	}
	audio, okA := pick(a.Audio, b.Audio)
	sub, okS := pick(a.Subtitle, b.Subtitle)
	return Languages{Audio: audio, Subtitle: sub}, okA && okS
}

// lockLanguages locks the profiles the apply writes languages to and refuses
// it when one's languages moved since the preview.
func (s *Service) lockLanguages(ctx context.Context, writes []languageWrite) error {
	for _, w := range writes {
		cur, err := s.languages.ReadLanguages(ctx, w.profile, true)
		if errors.Is(err, shared.ErrNotFound) {
			return ErrPreviewStale
		}
		if err != nil {
			return err
		}
		if cur != w.saw {
			return ErrPreviewStale
		}
	}
	return nil
}

// checkMapping refuses the apply when an included user's mapping is not the
// one the preview was built with, or its user or profile is gone.
func (s *Service) checkMapping(ctx context.Context, key srcKey, pv *preview, included []PreviewUser) error {
	current, err := s.mapping.ListMapping(ctx, key.plugin, key.source)
	if err != nil {
		return err
	}
	byUser := make(map[string]MappingEntry, len(current))
	for _, e := range current {
		byUser[e.SourceUserID] = e
	}
	for _, u := range included {
		was := pv.mapping[u.Entry.SourceUserID]
		now, ok := byUser[u.Entry.SourceUserID]
		if !ok || now.UserID != was.UserID || now.ProfileID != was.ProfileID {
			return ErrMappingChanged
		}
		usr, err := s.users.GetByID(ctx, was.UserID)
		if errors.Is(err, shared.ErrNotFound) || (err == nil && usr == nil) {
			return ErrMappingChanged
		}
		if err != nil {
			return err
		}
		p, err := s.profiles.GetByID(ctx, was.ProfileID)
		if errors.Is(err, shared.ErrNotFound) || (err == nil && (p == nil || p.UserID != was.UserID)) {
			return ErrMappingChanged
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// applyRows is what the included users write, with the Evey state each row
// must still have. Two included users on the same profile and item (two
// source accounts mapped to one profile) write one row: their decisions
// merged, resolved against the same Evey state.
func applyRows(pv *preview, included []PreviewUser) (updates, inserts []StateRow, expected map[StateKey]WatchState) {
	expected = map[StateKey]WatchState{}
	merged := map[StateKey]*previewRow{}
	var order []StateKey
	for _, u := range included {
		for _, r := range pv.rows[u.Entry.SourceUserID] {
			prev := merged[r.key]
			if prev == nil {
				cp := r
				merged[r.key] = &cp
				order = append(order, r.key)
				expected[r.key] = r.evey
				continue
			}
			prev.imp = mergeState(prev.imp, r.imp)
			prev.final, _ = Resolve(prev.evey, prev.imp)
		}
	}
	for _, k := range order {
		r := merged[k]
		row := StateRow{Key: k, State: r.final}
		if r.evey.Exists {
			updates = append(updates, row)
		} else {
			inserts = append(inserts, row)
		}
	}
	return updates, inserts, expected
}

// appliedReport is the stored report of an applied import: the included
// users' records, and what the apply wrote for each.
func appliedReport(pv *preview, included []PreviewUser, langs []languageWrite, extra *extrasWrites, at time.Time) Report {
	rep := Report{
		StartedAt:    pv.status.StartedAt,
		FinishedAt:   at,
		UsersTotal:   len(included),
		UsersDone:    len(included),
		SkippedUsers: slices.Clone(pv.SkippedUsers),
		Errors:       slices.Clone(pv.Errors),
	}
	for _, sk := range pv.SkippedUsers {
		rep.Counts.SkippedUser += sk.Records
	}
	for _, u := range included {
		rep.Counts.add(Counts{Received: u.Received, Imported: u.Matched, Unmatched: u.Unmatched, Ignored: u.Ignored})
		rep.AppliedUsers = append(rep.AppliedUsers, appliedUser(pv, u, langs, extra))
		for _, it := range u.UnmatchedItems {
			if len(rep.UnmatchedItems) < maxUnmatchedKept {
				rep.UnmatchedItems = append(rep.UnmatchedItems, it)
			}
		}
	}
	return rep
}

// appliedUser is what the apply wrote for one included user. A row or a
// mark two users share is counted for the first one, the one written.
func appliedUser(pv *preview, u PreviewUser, langs []languageWrite, extra *extrasWrites) AppliedUser {
	sid := u.Entry.SourceUserID
	a := AppliedUser{
		SourceUserName:    cmp.Or(u.Entry.SourceUserName, sid),
		UserName:          u.UserName,
		ProfileName:       u.ProfileName,
		NewlyWatched:      u.Tally.NewlyWatched,
		PositionsNew:      u.Tally.PositionsNew,
		PositionsReplaced: u.Tally.PositionsReplaced,
		PlayCountsRaised:  u.Tally.PlayCountsRaised,
		LastPlayedUpdated: u.Tally.LastPlayedUpdated,
		UpToDate:          pv.unchanged[sid],
	}
	for _, w := range langs {
		if w.profile == u.Entry.ProfileID && slices.Contains(w.users, sid) {
			a.Languages = true
		}
	}
	if extra != nil {
		if x := extra.byUser[sid]; x != nil {
			a.FavoritesAdded, a.RatingsSet = x.FavoritesAdded, x.RatingsSet
			a.PlaylistsCreated, a.PlaylistsCompleted = x.PlaylistsCreated, x.PlaylistsCompleted
			a.Avatar, a.Parental, a.LibraryAccess = x.Avatar, x.Parental, x.LibraryAccess
		}
	}
	return a
}
