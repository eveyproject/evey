package historyimport

// extras.go - what an import copies besides the watch states: favorites,
// likes, playlists, the picture, the parental limits and the library access.
// Each is opt-in per source user at the apply (UserChoice), and each follows
// the import's rule: it adds, it never takes away what Evey has.
//
//   - favorites: added, never removed;
//   - likes: set only where the profile has no opinion (absent or 0); a
//     different opinion in Evey is kept;
//   - playlists: by name on the profile; absent, a manual playlist is created
//     with the matched items in the source's order; present (manual), the
//     matched items it lacks are appended in order; a smart playlist of
//     that name is left alone. Evey's item cap holds;
//   - picture: copied to the profile, replacing its own;
//   - parental: the source's age limit and blocked tags replace the
//     profile's, parental controls on; the PIN and the kids flag are never
//     touched;
//   - library access: per Evey USER (every profile of it); the source's
//     libraries resolved to Evey's by name, else by the last segment of a
//     folder path. All libraries lifts the restriction.
//
// The apply locks what it writes and refuses the whole import when the
// profile, the user or a playlist changed since the preview. A favorite or
// a like that appeared meanwhile is simply skipped.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/eveyproject/evey/internal/domain/shared"
)

const (
	// maxPlaylistItems is Evey's own cap on a playlist (app/playlist).
	maxPlaylistItems = 500
	// maxSourceTags bounds the blocked tags of a source user, maxTagLength
	// one tag.
	maxSourceTags = 100
	maxTagLength  = 64
	// maxParentalAge bounds a source's age limit.
	maxParentalAge = 99
)

// Categories of a UserChoice, as a ChoiceError names them.
const (
	CategoryFavorites     = "favorites"
	CategoryRatings       = "ratings"
	CategoryPlaylists     = "playlists"
	CategoryAvatar        = "avatar"
	CategoryParental      = "parental"
	CategoryLibraryAccess = "library_access"
)

// UserChoice is what an apply writes for one included source user besides
// its watch history.
type UserChoice struct {
	SourceUserID  string
	Favorites     bool
	Ratings       bool
	Playlists     bool
	Avatar        bool
	Parental      bool
	LibraryAccess bool
}

// ChoiceError refuses an apply asked for a category of a source user the
// preview offers nothing for: excluded, unknown, nothing to do, or two
// source users writing different values to one profile or user.
type ChoiceError struct {
	SourceUserID string
	Category     string
}

func (e *ChoiceError) Error() string {
	return "history import: nothing to apply for " + e.Category + " of source user " + e.SourceUserID
}

// Parental is a parental limit: HasLimit with MaxAge (0 = all ages only),
// and the blocked tags.
type Parental struct {
	HasLimit bool
	MaxAge   int
	Tags     []string
}

// SourceLibraries is a source user's library access resolved to Evey's.
// Known is false when the source said nothing (an older plugin): no change is
// then offered.
type SourceLibraries struct {
	Known      bool
	All        bool
	Names      []string // the Evey libraries found
	IDs        []string // their ids, sorted
	Unresolved []string // source libraries Evey has no counterpart for
	source     []sourceLibrary
}

type sourceLibrary struct {
	name  string
	paths []string
}

// usable says whether the resolved access can be written: all, or at least
// one Evey library (a list where nothing resolved would hide everything).
func (l SourceLibraries) usable() bool { return l.Known && (l.All || len(l.IDs) > 0) }

// Library is an Evey library as the resolution reads it.
type Library struct {
	ID    string
	Name  string
	Paths []string
}

// ProfileState is what the import reads and writes of a profile besides its
// languages.
type ProfileState struct {
	AvatarPath      string
	IsKids          bool
	HasPIN          bool
	ParentalEnabled bool
	MaxAge          *int
	Tags            []string
}

func sameProfileState(a, b ProfileState) bool {
	return a.AvatarPath == b.AvatarPath && a.IsKids == b.IsKids && a.HasPIN == b.HasPIN &&
		a.ParentalEnabled == b.ParentalEnabled && equalAge(a.MaxAge, b.MaxAge) && slices.Equal(a.Tags, b.Tags)
}

func equalAge(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// LibraryAccess is an Evey user's library access: restricted to IDs (sorted)
// or not.
type LibraryAccess struct {
	Restricted bool
	IDs        []string
}

// PlaylistState is a playlist of a profile, its items in order.
type PlaylistState struct {
	ID     string
	Name   string
	Manual bool
	Items  []string
}

// RatingRow is a like (1) or dislike (-1) to write.
type RatingRow struct {
	Key   StateKey
	Value int
}

// Extras reads and writes what the opt-in categories touch. The writes run in
// the apply's transaction.
type Extras interface {
	Libraries(ctx context.Context) ([]Library, error)
	// ReadMarks is the favorites and the non-zero ratings among the keys.
	ReadMarks(ctx context.Context, keys []StateKey) (map[StateKey]bool, map[StateKey]int, error)
	// ReadProfile is shared.ErrNotFound for an unknown profile; forUpdate
	// locks the row.
	ReadProfile(ctx context.Context, profileID shared.ProfileID, forUpdate bool) (ProfileState, error)
	ReadLibraryAccess(ctx context.Context, userID shared.UserID, forUpdate bool) (LibraryAccess, error)
	ListPlaylists(ctx context.Context, profileID shared.ProfileID, forUpdate bool) ([]PlaylistState, error)
	// AddFavorites adds the favorites that do not exist.
	AddFavorites(ctx context.Context, keys []StateKey) error
	// AddRatings sets the ratings where the profile has none or 0.
	AddRatings(ctx context.Context, rows []RatingRow) error
	CreatePlaylist(ctx context.Context, profileID shared.ProfileID, name string, items []string) error
	AppendPlaylistItems(ctx context.Context, playlistID string, items []string) error
	// WriteParental sets the age limit (nil: none) and the blocked tags with
	// parental controls on; the PIN and the kids flag stay.
	WriteParental(ctx context.Context, profileID shared.ProfileID, maxAge *int, tags []string) error
	WriteAvatarPath(ctx context.Context, profileID shared.ProfileID, avatarPath string) error
	// WriteLibraryAccess restricts the user to ids, or lifts the restriction
	// when all.
	WriteLibraryAccess(ctx context.Context, userID shared.UserID, all bool, ids []string) error
}

// AvatarFiles stores profile pictures where the app serves them.
type AvatarFiles interface {
	// Save writes a new file and returns the path to keep in avatar_path.
	Save(profileID shared.ProfileID, data []byte) (string, error)
	// Remove deletes a stored picture; a missing one is not an error.
	Remove(avatarPath string)
}

// UserExtras is what the opt-in categories would do for a preview user.
type UserExtras struct {
	FavoritesNew     int
	FavoritesPresent int
	RatingsNew       int
	RatingsPresent   int
	RatingsKept      int
	Playlists        []PreviewPlaylist
	AvatarAvailable  bool
	ProfileHasAvatar bool
	SourceParental   Parental
	ProfileParental  Parental
	// ProfileParentalEffective: the profile is actually restricted (a kids
	// profile, or parental controls on with a PIN) once the apply wrote the
	// source's limit when ParentalChange, else today.
	ProfileParentalEffective bool
	ParentalChange           bool
	SourceLibraries          SourceLibraries
	UserAllLibraries         bool
	UserLibraries            []string
	LibraryAccessChange      bool
}

// PreviewPlaylist is a source playlist as the apply would write it.
type PreviewPlaylist struct {
	Name         string
	Exists       bool
	ItemsTotal   int
	ItemsMatched int
	ItemsNew     int
}

// extrasPlan is what the apply writes for one source user, and the Evey
// state it must still find.
type extrasPlan struct {
	userID    shared.UserID
	profileID shared.ProfileID
	favorites []StateKey
	ratings   []RatingRow
	playlists []playlistPlan
	avatar    []byte
	parental  *Parental
	profile   ProfileState // as the preview read it
	library   *libraryPlan
}

// playlistPlan is one playlist to create (existingID "") or complete.
type playlistPlan struct {
	name       string
	existingID string
	saw        []string // the existing playlist's items
	items      []string // to add, in order
}

type libraryPlan struct {
	saw LibraryAccess
	all bool
	ids []string
}

// sourceParental reads a source user's limits, bounded: an age within
// 0..maxParentalAge, tags trimmed, each once (case-insensitive), at most
// maxSourceTags.
func sourceParental(has bool, age int, tags []string) Parental {
	p := Parental{HasLimit: has}
	if has {
		p.MaxAge = min(max(age, 0), maxParentalAge)
	}
	seen := map[string]bool{}
	for _, t := range tags {
		t = truncate(strings.TrimSpace(t), maxTagLength)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		p.Tags = append(p.Tags, t)
		if len(p.Tags) == maxSourceTags {
			break
		}
	}
	return p
}

// active says whether the source has anything to copy.
func (p Parental) active() bool { return p.HasLimit || len(p.Tags) > 0 }

// resolveLibraries resolves each source user's libraries to Evey's. A failed
// read leaves them unresolved: nothing is then offered.
func (s *Service) resolveLibraries(ctx context.Context, users []SourceUser) error {
	if s.extras == nil {
		return nil
	}
	need := false
	for _, u := range users {
		need = need || len(u.Libraries.source) > 0
	}
	if !need {
		return nil
	}
	libs, err := s.extras.Libraries(ctx)
	if err != nil {
		return fmt.Errorf("historyimport: list libraries: %w", err)
	}
	for i := range users {
		resolveSourceLibraries(&users[i].Libraries, libs)
	}
	return nil
}

// resolveSourceLibraries matches each source library to the Evey libraries
// of the same name (case-insensitive, trimmed), else to those with a folder
// whose last path segment is one of the source's.
func resolveSourceLibraries(l *SourceLibraries, libs []Library) {
	if l.All {
		return
	}
	ids := map[string]string{}
	for _, src := range l.source {
		var hit []Library
		for _, lib := range libs {
			if strings.EqualFold(strings.TrimSpace(lib.Name), strings.TrimSpace(src.name)) {
				hit = append(hit, lib)
			}
		}
		if len(hit) == 0 {
			for _, lib := range libs {
				if sharesLastSegment(lib.Paths, src.paths) {
					hit = append(hit, lib)
				}
			}
		}
		if len(hit) == 0 {
			l.Unresolved = append(l.Unresolved, src.name)
			continue
		}
		for _, lib := range hit {
			ids[lib.ID] = lib.Name
		}
	}
	for id := range ids {
		l.IDs = append(l.IDs, id)
	}
	slices.Sort(l.IDs)
	for _, id := range l.IDs {
		l.Names = append(l.Names, ids[id])
	}
}

// sharesLastSegment says whether a path of a and a path of b end in the same
// folder name (case-insensitive): "/data/Films" and "D:\Media\films".
func sharesLastSegment(a, b []string) bool {
	for _, x := range a {
		lx := lastSegment(x)
		if lx == "" {
			continue
		}
		for _, y := range b {
			if strings.EqualFold(lx, lastSegment(y)) {
				return true
			}
		}
	}
	return false
}

func lastSegment(p string) string {
	p = normalizePath(p)
	if p == "" {
		return ""
	}
	return path.Base(p)
}

// previewExtras fills a preview user's opt-in categories and returns the
// plan an apply would write. Without the Extras dependency nothing is
// offered.
func (s *Service) previewExtras(ctx context.Context, rn *run, u *PreviewUser, libNames map[string]string) (*extrasPlan, error) {
	if s.extras == nil {
		return nil, nil
	}
	e := u.Entry
	plan := &extrasPlan{userID: e.UserID, profileID: e.ProfileID}
	x := &u.Extras
	prof, err := s.extras.ReadProfile(ctx, e.ProfileID, false)
	if errors.Is(err, shared.ErrNotFound) {
		// The apply refuses a profile that is gone (checkMapping).
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("historyimport: read profile: %w", err)
	}
	plan.profile = prof
	x.ProfileHasAvatar = prof.AvatarPath != ""
	x.ProfileParental = Parental{HasLimit: prof.MaxAge != nil, Tags: slices.Clone(prof.Tags)}
	if prof.MaxAge != nil {
		x.ProfileParental.MaxAge = *prof.MaxAge
	}
	x.ProfileParentalEffective = restricted(prof)

	if src, ok := rn.sources[e.SourceUserID]; ok {
		if raw := avatarBytes(src.AvatarDataURL); raw != nil && s.avatars != nil {
			x.AvatarAvailable = true
			plan.avatar = raw
		}
		x.SourceParental = src.Parental
		if src.Parental.active() && parentalDiffers(src.Parental, prof) {
			x.ParentalChange = true
			p := src.Parental
			plan.parental = &p
			after := prof
			after.ParentalEnabled = true
			after.MaxAge = nil
			if p.HasLimit {
				age := p.MaxAge
				after.MaxAge = &age
			}
			after.Tags = p.Tags
			x.ProfileParentalEffective = restricted(after)
		}
		x.SourceLibraries = src.Libraries
	}

	access, err := s.extras.ReadLibraryAccess(ctx, e.UserID, false)
	if err != nil && !errors.Is(err, shared.ErrNotFound) {
		return nil, fmt.Errorf("historyimport: read library access: %w", err)
	}
	if err == nil {
		x.UserAllLibraries = !access.Restricted
		for _, id := range access.IDs {
			if n, ok := libNames[id]; ok {
				x.UserLibraries = append(x.UserLibraries, n)
			}
		}
		if sl := x.SourceLibraries; sl.usable() && (sl.All == access.Restricted || (!sl.All && !slices.Equal(sl.IDs, access.IDs))) {
			x.LibraryAccessChange = true
			plan.library = &libraryPlan{saw: access, all: sl.All, ids: slices.Clone(sl.IDs)}
		}
	}

	if acc := rn.users[e.SourceUserID]; acc != nil {
		if err := s.previewMarks(ctx, acc, x, plan); err != nil {
			return nil, err
		}
		if err := s.previewPlaylists(ctx, acc, x, plan); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// restricted is user.Profile.IsParentalRestricted on a ProfileState: a kids
// profile, or parental controls on, something to enforce and a PIN.
func restricted(p ProfileState) bool {
	if p.IsKids {
		return true
	}
	return p.ParentalEnabled && (p.MaxAge != nil || len(p.Tags) > 0) && p.HasPIN
}

// parentalDiffers says whether writing the source's limits would change the
// profile: another limit, another tag set, or parental controls off.
func parentalDiffers(src Parental, prof ProfileState) bool {
	if !prof.ParentalEnabled || src.HasLimit != (prof.MaxAge != nil) {
		return true
	}
	if src.HasLimit && src.MaxAge != *prof.MaxAge {
		return true
	}
	return !sameTags(src.Tags, prof.Tags)
}

func sameTags(a, b []string) bool {
	fold := func(in []string) []string {
		out := make([]string, 0, len(in))
		for _, t := range in {
			out = append(out, strings.ToLower(t))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(fold(a), fold(b))
}

// avatarBytes decodes a data: URL AvatarDataURL built; nil when none.
func avatarBytes(dataURL string) []byte {
	_, b64, ok := strings.Cut(dataURL, ";base64,")
	if !ok || !strings.HasPrefix(dataURL, "data:image/") {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return nil
	}
	return raw
}

// previewMarks counts the favorites and ratings against the profile's.
func (s *Service) previewMarks(ctx context.Context, acc *userAcc, x *UserExtras, plan *extrasPlan) error {
	if len(acc.markOrder) == 0 {
		return nil
	}
	favs, ratings, err := s.extras.ReadMarks(ctx, acc.markOrder)
	if err != nil {
		return fmt.Errorf("historyimport: read favorites and ratings: %w", err)
	}
	for _, k := range acc.markOrder {
		m := acc.marks[k]
		if m.favorite {
			if favs[k] {
				x.FavoritesPresent++
			} else {
				x.FavoritesNew++
				plan.favorites = append(plan.favorites, k)
			}
		}
		if m.rating != 0 {
			switch cur := ratings[k]; cur {
			case 0:
				x.RatingsNew++
				plan.ratings = append(plan.ratings, RatingRow{Key: k, Value: m.rating})
			case m.rating:
				x.RatingsPresent++
			default:
				x.RatingsKept++
			}
		}
	}
	return nil
}

// previewPlaylists matches the source playlists by name to the profile's.
func (s *Service) previewPlaylists(ctx context.Context, acc *userAcc, x *UserExtras, plan *extrasPlan) error {
	if len(acc.playlistOrder) == 0 {
		return nil
	}
	existing, err := s.extras.ListPlaylists(ctx, plan.profileID, false)
	if err != nil {
		return fmt.Errorf("historyimport: list playlists: %w", err)
	}
	for _, key := range acc.playlistOrder {
		pa := acc.playlists[key]
		pp := PreviewPlaylist{Name: pa.name, ItemsTotal: pa.total, ItemsMatched: pa.matched}
		cur := playlistByName(existing, pa.name)
		pp.Exists = cur != nil
		var add []string
		switch {
		case cur == nil:
			add = pa.items[:min(len(pa.items), maxPlaylistItems)]
		case cur.Manual:
			for _, it := range pa.items {
				if len(cur.Items)+len(add) >= maxPlaylistItems {
					break
				}
				if !contains(cur.Items, it) && !contains(add, it) {
					add = append(add, it)
				}
			}
		}
		pp.ItemsNew = len(add)
		x.Playlists = append(x.Playlists, pp)
		if len(add) == 0 {
			continue
		}
		p := playlistPlan{name: pa.name, items: slices.Clone(add)}
		if cur != nil {
			p.existingID, p.saw = cur.ID, slices.Clone(cur.Items)
		}
		plan.playlists = append(plan.playlists, p)
	}
	return nil
}

// playlistByName is the profile's playlist of that name: the exact one, else
// the only one equal ignoring case.
func playlistByName(list []PlaylistState, name string) *PlaylistState {
	var folded []*PlaylistState
	for i := range list {
		n := strings.TrimSpace(list[i].Name)
		if n == name {
			return &list[i]
		}
		if strings.EqualFold(n, name) {
			folded = append(folded, &list[i])
		}
	}
	if len(folded) == 1 {
		return folded[0]
	}
	return nil
}

// libraryConflicts withdraws the library access change of the source users
// mapped to one Evey user with different libraries: which one wins is not
// for the import to guess. It returns a line per Evey user withdrawn, for
// the preview's errors.
func libraryConflicts(users []PreviewUser, plans map[string]*extrasPlan) []string {
	type set struct {
		all bool
		ids string
	}
	byUser := map[shared.UserID][]int{}
	var order []shared.UserID
	for i, u := range users {
		if !u.Extras.SourceLibraries.usable() {
			continue
		}
		if _, ok := byUser[u.Entry.UserID]; !ok {
			order = append(order, u.Entry.UserID)
		}
		byUser[u.Entry.UserID] = append(byUser[u.Entry.UserID], i)
	}
	var lines []string
	for _, uid := range order {
		idx := byUser[uid]
		first := users[idx[0]].Extras.SourceLibraries
		want := set{all: first.All, ids: strings.Join(first.IDs, ",")}
		differ := false
		for _, i := range idx[1:] {
			sl := users[i].Extras.SourceLibraries
			if (set{all: sl.All, ids: strings.Join(sl.IDs, ",")}) != want {
				differ = true
			}
		}
		if !differ {
			continue
		}
		for _, i := range idx {
			users[i].Extras.LibraryAccessChange = false
			if p := plans[users[i].Entry.SourceUserID]; p != nil {
				p.library = nil
			}
		}
		name := cmp.Or(users[idx[0]].UserName, string(uid))
		lines = append(lines, "library access of "+name+" is not offered: several source users map to it with different libraries")
	}
	return lines
}

// extrasWrites is what an apply writes besides the watch states and the
// languages, gathered from the choices.
type extrasWrites struct {
	favorites []StateKey
	ratings   []RatingRow
	playlists []playlistPlan
	plProfile []shared.ProfileID // the profile of each playlist plan
	profiles  []profileWrite     // by profile id
	libraries []libraryWrite     // by user id
	// byUser is, by source user id, what the writes hold of that user: the
	// opt-in fields of its AppliedUser.
	byUser map[string]*AppliedUser
}

type profileWrite struct {
	profile  shared.ProfileID
	saw      ProfileState
	avatar   []byte
	parental *Parental
}

type libraryWrite struct {
	user shared.UserID
	plan libraryPlan
}

func (w *extrasWrites) empty() bool {
	return len(w.favorites) == 0 && len(w.ratings) == 0 && len(w.playlists) == 0 &&
		len(w.profiles) == 0 && len(w.libraries) == 0
}

// gatherExtras checks the choices against the preview and gathers the
// writes. A choice for a user that is not included, a category with nothing
// to do, or two users writing different pictures, limits or library access
// to one profile or user refuse the apply.
func gatherExtras(pv *preview, included []PreviewUser, choices []UserChoice) (*extrasWrites, error) {
	w := &extrasWrites{byUser: map[string]*AppliedUser{}}
	if len(choices) == 0 {
		return w, nil
	}
	inc := map[string]bool{}
	for _, u := range included {
		inc[u.Entry.SourceUserID] = true
	}
	merged := map[string]UserChoice{}
	var order []string
	for _, c := range choices {
		prev, seen := merged[c.SourceUserID]
		if !seen {
			order = append(order, c.SourceUserID)
		}
		prev.SourceUserID = c.SourceUserID
		prev.Favorites = prev.Favorites || c.Favorites
		prev.Ratings = prev.Ratings || c.Ratings
		prev.Playlists = prev.Playlists || c.Playlists
		prev.Avatar = prev.Avatar || c.Avatar
		prev.Parental = prev.Parental || c.Parental
		prev.LibraryAccess = prev.LibraryAccess || c.LibraryAccess
		merged[c.SourceUserID] = prev
	}
	// Follow the preview's order: the first user's playlists and opinions are
	// written first.
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(userIndex(pv, a), userIndex(pv, b)) })
	profiles := map[shared.ProfileID]*profileWrite{}
	libraries := map[shared.UserID]*libraryWrite{}
	favSeen := map[StateKey]bool{}
	ratingSeen := map[StateKey]bool{}
	playlistSeen := map[string]bool{} // profile + folded name
	for _, sid := range order {
		c := merged[sid]
		if !c.Favorites && !c.Ratings && !c.Playlists && !c.Avatar && !c.Parental && !c.LibraryAccess {
			continue
		}
		plan := pv.extras[sid]
		refuse := func(category string) error { return &ChoiceError{SourceUserID: sid, Category: category} }
		if !inc[sid] || plan == nil {
			return nil, refuse(firstCategory(c))
		}
		got := &AppliedUser{}
		w.byUser[sid] = got
		if c.Favorites {
			if len(plan.favorites) == 0 {
				return nil, refuse(CategoryFavorites)
			}
			for _, k := range plan.favorites {
				if !favSeen[k] {
					favSeen[k] = true
					w.favorites = append(w.favorites, k)
					got.FavoritesAdded++
				}
			}
		}
		if c.Ratings {
			if len(plan.ratings) == 0 {
				return nil, refuse(CategoryRatings)
			}
			for _, r := range plan.ratings {
				if !ratingSeen[r.Key] {
					ratingSeen[r.Key] = true
					w.ratings = append(w.ratings, r)
					got.RatingsSet++
				}
			}
		}
		if c.Playlists {
			if len(plan.playlists) == 0 {
				return nil, refuse(CategoryPlaylists)
			}
			for _, p := range plan.playlists {
				w.playlists = append(w.playlists, p)
				w.plProfile = append(w.plProfile, plan.profileID)
				key := string(plan.profileID) + "\x00" + strings.ToLower(p.name)
				if p.existingID == "" && !playlistSeen[key] {
					got.PlaylistsCreated++
				} else {
					got.PlaylistsCompleted++
				}
				playlistSeen[key] = true
			}
		}
		if c.Avatar || c.Parental {
			pw := profiles[plan.profileID]
			if pw == nil {
				pw = &profileWrite{profile: plan.profileID, saw: plan.profile}
				profiles[plan.profileID] = pw
			}
			if c.Avatar {
				if plan.avatar == nil || (pw.avatar != nil && !bytes.Equal(pw.avatar, plan.avatar)) {
					return nil, refuse(CategoryAvatar)
				}
				pw.avatar = plan.avatar
				got.Avatar = true
			}
			if c.Parental {
				if plan.parental == nil || (pw.parental != nil && !sameParental(*pw.parental, *plan.parental)) {
					return nil, refuse(CategoryParental)
				}
				pw.parental = plan.parental
				got.Parental = true
			}
		}
		if c.LibraryAccess {
			lw := libraries[plan.userID]
			if plan.library == nil || (lw != nil && (lw.plan.all != plan.library.all || !slices.Equal(lw.plan.ids, plan.library.ids))) {
				return nil, refuse(CategoryLibraryAccess)
			}
			libraries[plan.userID] = &libraryWrite{user: plan.userID, plan: *plan.library}
			got.LibraryAccess = true
		}
	}
	for _, pw := range profiles {
		w.profiles = append(w.profiles, *pw)
	}
	slices.SortFunc(w.profiles, func(a, b profileWrite) int { return cmp.Compare(a.profile, b.profile) })
	for _, lw := range libraries {
		w.libraries = append(w.libraries, *lw)
	}
	slices.SortFunc(w.libraries, func(a, b libraryWrite) int { return cmp.Compare(a.user, b.user) })
	return w, nil
}

func userIndex(pv *preview, sid string) int {
	for i, u := range pv.Users {
		if u.Entry.SourceUserID == sid {
			return i
		}
	}
	return len(pv.Users)
}

func firstCategory(c UserChoice) string {
	switch {
	case c.Favorites:
		return CategoryFavorites
	case c.Ratings:
		return CategoryRatings
	case c.Playlists:
		return CategoryPlaylists
	case c.Avatar:
		return CategoryAvatar
	case c.Parental:
		return CategoryParental
	}
	return CategoryLibraryAccess
}

func sameParental(a, b Parental) bool {
	return a.HasLimit == b.HasLimit && a.MaxAge == b.MaxAge && sameTags(a.Tags, b.Tags)
}

// lockExtras locks the profiles, users and playlists the apply writes and
// refuses it when one changed since the preview.
func (s *Service) lockExtras(ctx context.Context, w *extrasWrites) error {
	for _, pw := range w.profiles {
		cur, err := s.extras.ReadProfile(ctx, pw.profile, true)
		if errors.Is(err, shared.ErrNotFound) {
			return ErrPreviewStale
		}
		if err != nil {
			return err
		}
		if !sameProfileState(cur, pw.saw) {
			return ErrPreviewStale
		}
	}
	for _, lw := range w.libraries {
		cur, err := s.extras.ReadLibraryAccess(ctx, lw.user, true)
		if errors.Is(err, shared.ErrNotFound) {
			return ErrPreviewStale
		}
		if err != nil {
			return err
		}
		if cur.Restricted != lw.plan.saw.Restricted || !slices.Equal(cur.IDs, lw.plan.saw.IDs) {
			return ErrPreviewStale
		}
	}
	locked := slices.Clone(w.plProfile)
	slices.Sort(locked)
	locked = slices.Compact(locked)
	for _, prof := range locked {
		cur, err := s.extras.ListPlaylists(ctx, prof, true)
		if err != nil {
			return err
		}
		for i, p := range w.playlists {
			if w.plProfile[i] != prof {
				continue
			}
			now := playlistByName(cur, p.name)
			switch {
			case p.existingID == "" && now != nil:
				return ErrPreviewStale
			case p.existingID != "" && (now == nil || now.ID != p.existingID || !now.Manual || !slices.Equal(now.Items, p.saw)):
				return ErrPreviewStale
			}
		}
	}
	return nil
}

// writeExtras writes the gathered extras, after lockExtras. Two users
// filling one playlist name on one profile write one playlist: the second
// appends to what the first created. It returns the picture files it
// stored, for the caller to remove when the transaction fails, and the ones
// they replace, to remove once it committed.
func (s *Service) writeExtras(ctx context.Context, w *extrasWrites) (stored, replaced []string, err error) {
	if len(w.favorites) > 0 {
		if err := s.extras.AddFavorites(ctx, w.favorites); err != nil {
			return stored, nil, err
		}
	}
	if len(w.ratings) > 0 {
		if err := s.extras.AddRatings(ctx, w.ratings); err != nil {
			return stored, nil, err
		}
	}
	type target struct {
		id    string
		items []string
	}
	written := map[string]*target{} // profile + folded name -> playlist
	for i, p := range w.playlists {
		key := string(w.plProfile[i]) + "\x00" + strings.ToLower(p.name)
		t := written[key]
		if t == nil && p.existingID != "" {
			t = &target{id: p.existingID, items: slices.Clone(p.saw)}
			written[key] = t
		}
		if t == nil {
			// Created here; a second user's plan of that name completes it.
			add := p.items[:min(len(p.items), maxPlaylistItems)]
			if err := s.extras.CreatePlaylist(ctx, w.plProfile[i], p.name, add); err != nil {
				return stored, nil, err
			}
			written[key] = &target{items: slices.Clone(add)}
			continue
		}
		var add []string
		for _, it := range p.items {
			if len(t.items)+len(add) >= maxPlaylistItems {
				break
			}
			if !contains(t.items, it) && !contains(add, it) {
				add = append(add, it)
			}
		}
		if len(add) == 0 {
			continue
		}
		if t.id == "" {
			// The playlist this apply created: find its id under the lock.
			cur, err := s.extras.ListPlaylists(ctx, w.plProfile[i], true)
			if err != nil {
				return stored, nil, err
			}
			pl := playlistByName(cur, p.name)
			if pl == nil {
				return stored, nil, ErrPreviewStale
			}
			t.id = pl.ID
		}
		if err := s.extras.AppendPlaylistItems(ctx, t.id, add); err != nil {
			return stored, nil, err
		}
		t.items = append(t.items, add...)
	}
	for _, pw := range w.profiles {
		if pw.parental != nil {
			var age *int
			if pw.parental.HasLimit {
				a := pw.parental.MaxAge
				age = &a
			}
			if err := s.extras.WriteParental(ctx, pw.profile, age, slices.Clone(pw.parental.Tags)); err != nil {
				return stored, nil, err
			}
		}
		if pw.avatar != nil && s.avatars != nil {
			p, err := s.avatars.Save(pw.profile, pw.avatar)
			if err != nil {
				return stored, nil, fmt.Errorf("historyimport: store picture: %w", err)
			}
			stored = append(stored, p)
			if err := s.extras.WriteAvatarPath(ctx, pw.profile, p); err != nil {
				return stored, nil, err
			}
			if pw.saw.AvatarPath != "" && pw.saw.AvatarPath != p {
				replaced = append(replaced, pw.saw.AvatarPath)
			}
		}
	}
	for _, lw := range w.libraries {
		if err := s.extras.WriteLibraryAccess(ctx, lw.user, lw.plan.all, lw.plan.ids); err != nil {
			return stored, nil, err
		}
	}
	return stored, replaced, nil
}
