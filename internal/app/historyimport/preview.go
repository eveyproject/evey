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
var changeRank = map[string]int{ChangePositionReplaced: 0, ChangeWatched: 1, ChangePositionNew: 2, ChangePlayCount: 3}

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
		ID: id.New("hip-"), PluginID: pluginID,
		CreatedAt: now, ExpiresAt: now.Add(PreviewTTL),
		mapping: make(map[string]MappingEntry, len(entries)),
		rows:    map[string][]previewRow{},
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
	s.mu.Lock()
	pv.SkippedUsers = slices.Clone(rn.status.SkippedUsers)
	pv.Errors = slices.Clone(rn.status.Errors)
	s.mu.Unlock()
	return pv, nil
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

// currentPreview is the plugin's preview while it can be applied. Caller
// holds s.mu.
func (s *Service) currentPreview(pluginID string) *preview {
	pv := s.previews[pluginID]
	if pv == nil || !s.now().Before(pv.ExpiresAt) {
		return nil
	}
	return pv
}

// dropExpired frees an expired preview's rows, keeping what tells "expired"
// from "missing".
func (s *Service) dropExpired(pluginID, previewID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pv := s.previews[pluginID]; pv != nil && pv.ID == previewID && !s.applying[pluginID] && !s.now().Before(pv.ExpiresAt) {
		s.previews[pluginID] = &preview{ID: pv.ID, PluginID: pluginID, CreatedAt: pv.CreatedAt, ExpiresAt: pv.ExpiresAt}
	}
}

// GetPreview is the plugin's current preview; nil when there is none or it
// expired.
func (s *Service) GetPreview(ctx context.Context, pluginID string) (*Preview, error) {
	if _, err := s.importPlugin(ctx, pluginID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pv := s.currentPreview(pluginID)
	if pv == nil {
		return nil, nil
	}
	out := pv.Preview
	out.Users = slices.Clone(pv.Users)
	out.SkippedUsers = slices.Clone(pv.SkippedUsers)
	out.Errors = slices.Clone(pv.Errors)
	return &out, nil
}

// DiscardPreview drops the plugin's preview, if any.
func (s *Service) DiscardPreview(ctx context.Context, pluginID string) error {
	if _, err := s.importPlugin(ctx, pluginID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applying[pluginID] {
		return ErrImportRunning
	}
	delete(s.previews, pluginID)
	delete(s.failed, pluginID)
	return nil
}

// Apply writes the preview, minus the excluded source users, exactly as it
// was shown. The preview is consumed on success and the report stored.
func (s *Service) Apply(ctx context.Context, pluginID, previewID string, excluded []string, appliedBy string) (Status, error) {
	if _, err := s.importPlugin(ctx, pluginID); err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	if s.runs[pluginID] != nil || s.applying[pluginID] {
		s.mu.Unlock()
		return Status{}, ErrImportRunning
	}
	pv := s.previews[pluginID]
	switch {
	case pv == nil || previewID == "" || pv.ID != previewID:
		s.mu.Unlock()
		return Status{}, ErrPreviewMissing
	case !s.now().Before(pv.ExpiresAt):
		s.mu.Unlock()
		return Status{}, ErrPreviewExpired
	}
	s.applying[pluginID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.applying, pluginID)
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
	if err := s.checkMapping(ctx, pluginID, pv, included); err != nil {
		return Status{}, err
	}
	updates, inserts, expected := applyRows(pv, included)
	rep := appliedReport(pv, included, s.now().UTC())
	write := func(ctx context.Context) error {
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
		return s.reports.SaveReport(ctx, pluginID, rep)
	}
	var err error
	if s.uow != nil {
		err = s.uow.Do(ctx, write)
	} else {
		err = write(ctx)
	}
	if err != nil {
		if errors.Is(err, ErrPreviewStale) {
			return Status{}, ErrPreviewStale
		}
		return Status{}, fmt.Errorf("historyimport: apply: %w", err)
	}
	s.mu.Lock()
	if s.previews[pluginID] == pv {
		delete(s.previews, pluginID)
	}
	s.mu.Unlock()
	slog.InfoContext(ctx, "history import applied", slog.String("plugin", pluginID),
		slog.String("applied_by", appliedBy), slog.Int("users", len(included)),
		slog.Int("excluded", len(pv.Users)-len(included)), slog.Int("rows", len(updates)+len(inserts)))
	return Status{Report: rep, Phase: PhaseApplied}, nil
}

// checkMapping refuses the apply when an included user's mapping is not the
// one the preview was built with, or its user or profile is gone.
func (s *Service) checkMapping(ctx context.Context, pluginID string, pv *preview, included []PreviewUser) error {
	current, err := s.mapping.ListMapping(ctx, pluginID)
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
// users' records.
func appliedReport(pv *preview, included []PreviewUser, at time.Time) Report {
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
		for _, it := range u.UnmatchedItems {
			if len(rep.UnmatchedItems) < maxUnmatchedKept {
				rep.UnmatchedItems = append(rep.UnmatchedItems, it)
			}
		}
	}
	return rep
}
