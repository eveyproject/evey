package historyimport

// sourceinfo.go - what a source user carries besides its id and name: the
// picture, the language settings, and the Evey user and profile its name
// suggests.
//
// Everything here comes from another server through a plugin, so it is
// checked and normalized before the administrator sees it, and a value that
// does not pass is dropped, never an error: a missing picture or language
// does not stop an import.

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/langcode"
)

const (
	// MaxAvatarBytes bounds a source user's picture once decoded: the list
	// carries every user's in one answer.
	MaxAvatarBytes = 32 * 1024
	// maxSubtitleModeLength bounds the source's word for its subtitle mode,
	// shown as is.
	maxSubtitleModeLength = 32
	// maxSourcePathLength bounds a source library's folder path.
	maxSourcePathLength = 4096
)

// avatarTypes are the pictures a browser shows without risk; anything else
// (an SVG can carry script, HTML is not a picture) is dropped.
var avatarTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
}

// AvatarDataURL turns a plugin's base64 picture into a data: URL, or "" when
// it is empty, not base64, larger than MaxAvatarBytes, or not a PNG, JPEG,
// GIF or WebP by its bytes (the plugin's word for the type is not asked).
func AvatarDataURL(b64 string) string {
	b64 = strings.TrimSpace(b64)
	if b64 == "" || len(b64) > base64.StdEncoding.EncodedLen(MaxAvatarBytes) {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
	}
	if err != nil || len(raw) == 0 || len(raw) > MaxAvatarBytes {
		return ""
	}
	ct := http.DetectContentType(raw)
	if !avatarTypes[ct] {
		return ""
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

// NormalizeLanguage folds a source's language setting ("fre", "pt-BR",
// "French") to the ISO 639-1 code Evey stores, or "" when it is unset or
// names no language Evey knows ("C." on Plex, "und").
func NormalizeLanguage(s string) string {
	code := langcode.Normalize(s)
	if len(code) != 2 || code[0] < 'a' || code[0] > 'z' || code[1] < 'a' || code[1] > 'z' {
		return ""
	}
	return code
}

// subtitleMode is the source's own word, for information only.
func subtitleMode(s string) string {
	return truncate(strings.TrimSpace(s), maxSubtitleModeLength)
}

// Languages is a profile's audio and subtitle language, one code each ("" when
// none).
type Languages struct {
	Audio    string
	Subtitle string
}

// ProfileLanguages reads and writes the languages of a profile. Evey keeps
// them in two places: the profile's language columns, which the server reads
// to pick a track, and the preferences the settings page writes.
type ProfileLanguages interface {
	// ReadLanguages is the profile's languages as EffectiveLanguages reads
	// them; forUpdate locks the profile row until the ambient transaction
	// ends. An unknown profile is shared.ErrNotFound.
	ReadLanguages(ctx context.Context, profileID shared.ProfileID, forUpdate bool) (Languages, error)
	// WriteLanguages sets the non-empty languages in both places: the
	// column as a one-code list, the preference key as that code.
	WriteLanguages(ctx context.Context, profileID shared.ProfileID, l Languages) error
}

// EffectiveLanguages is what a profile's languages are: the first code of
// each column when it has one, else the first code of the preference
// ("audio_languages" / "subtitle_languages", a comma list).
func EffectiveLanguages(audioCol, subtitleCol []string, prefs map[string]string) Languages {
	return Languages{
		Audio:    firstLanguage(audioCol, prefs["audio_languages"]),
		Subtitle: firstLanguage(subtitleCol, prefs["subtitle_languages"]),
	}
}

func firstLanguage(col []string, pref string) string {
	for _, c := range col {
		if c = strings.TrimSpace(c); c != "" {
			return c
		}
	}
	for c := range strings.SplitSeq(pref, ",") {
		if c = strings.TrimSpace(c); c != "" {
			return c
		}
	}
	return ""
}

// languagesChange says whether applying the source's languages would change
// the profile's: the source has one and it differs.
func languagesChange(src, profile Languages) bool {
	return (src.Audio != "" && src.Audio != profile.Audio) ||
		(src.Subtitle != "" && src.Subtitle != profile.Subtitle)
}

// sourceUser reads one user of the plugin's answer, checked and normalized.
func sourceUser(ctx context.Context, pluginID string, hu plugin.HistoryUser) SourceUser {
	u := SourceUser{
		ID:               strings.TrimSpace(hu.ID),
		Name:             truncate(strings.TrimSpace(hu.Name), maxSourceIDLength),
		AudioLanguage:    NormalizeLanguage(hu.AudioLanguage),
		SubtitleLanguage: NormalizeLanguage(hu.SubtitleLanguage),
		SubtitleMode:     subtitleMode(hu.SubtitleMode),
		Parental:         sourceParental(hu.HasParentalLimit, hu.ParentalMaxAge, hu.BlockedTags),
	}
	// A plugin that says neither "all" nor a library says nothing: an older
	// one. Reading that as "no library" would hide everything.
	u.Libraries.All = hu.AllLibraries
	u.Libraries.Known = hu.AllLibraries || len(hu.Libraries) > 0
	if !hu.AllLibraries {
		for _, l := range hu.Libraries {
			name := truncate(strings.TrimSpace(l.Name), maxSourceIDLength)
			if name == "" {
				continue
			}
			sl := sourceLibrary{name: name}
			for _, p := range l.Paths {
				if p = strings.TrimSpace(p); p != "" && len(p) <= maxSourcePathLength {
					sl.paths = append(sl.paths, p)
				}
			}
			u.Libraries.source = append(u.Libraries.source, sl)
		}
		u.Libraries.Known = len(u.Libraries.source) > 0
	}
	if hu.AvatarBase64 != "" {
		u.AvatarDataURL = AvatarDataURL(hu.AvatarBase64)
		if u.AvatarDataURL == "" {
			slog.DebugContext(ctx, "history import: source user picture dropped",
				slog.String("plugin", pluginID), slog.String("source_user", u.ID), slog.Int("base64_length", len(hu.AvatarBase64)))
		}
	}
	return u
}

type userLister interface {
	List(ctx context.Context) ([]*user.User, error)
}

type profileLister interface {
	GetByUserID(ctx context.Context, userID shared.UserID) ([]*user.Profile, error)
}

// suggest fills each source user's suggested Evey user and profile: the one
// user whose username is the source name (case-insensitive), and its profile
// of that name, else its default profile. A failed read only leaves the
// suggestions out.
func (s *Service) suggest(ctx context.Context, users []SourceUser) {
	if s.userList == nil || s.profileList == nil || len(users) == 0 {
		return
	}
	all, err := s.userList.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "history import: list users for the suggestions", slog.Any("err", err))
		return
	}
	profiles := map[shared.UserID][]*user.Profile{}
	for i := range users {
		name := strings.TrimSpace(users[i].Name)
		if name == "" {
			continue
		}
		var match *user.User
		n := 0
		for _, u := range all {
			if u != nil && strings.EqualFold(strings.TrimSpace(u.Username), name) {
				match = u
				n++
			}
		}
		if n != 1 {
			continue
		}
		ps, ok := profiles[match.ID]
		if !ok {
			if ps, err = s.profileList.GetByUserID(ctx, match.ID); err != nil {
				slog.WarnContext(ctx, "history import: list profiles for the suggestions", slog.Any("err", err))
				ps = nil
			}
			profiles[match.ID] = ps
		}
		users[i].SuggestedUserID = match.ID
		users[i].SuggestedProfileID = suggestedProfile(ps, name)
	}
}

func suggestedProfile(ps []*user.Profile, name string) shared.ProfileID {
	var def shared.ProfileID
	for _, p := range ps {
		if p == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return p.ID
		}
		if p.IsDefault && def == "" {
			def = p.ID
		}
	}
	return def
}
