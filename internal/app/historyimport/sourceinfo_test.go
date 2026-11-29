package historyimport

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
)

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 32)...)
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, make([]byte, 32)...)
)

func TestAvatarDataURL(t *testing.T) {
	std := base64.StdEncoding.EncodeToString
	assert.Equal(t, "data:image/png;base64,"+std(pngBytes), AvatarDataURL(std(pngBytes)))
	assert.Equal(t, "data:image/jpeg;base64,"+std(jpegBytes), AvatarDataURL(" "+std(jpegBytes)+"\n"))
	assert.Equal(t, "data:image/png;base64,"+std(pngBytes), AvatarDataURL(base64.RawStdEncoding.EncodeToString(pngBytes)),
		"unpadded base64 is read, the URL is padded")

	big := append(bytes.Clone(pngBytes), make([]byte, MaxAvatarBytes)...)
	assert.Empty(t, AvatarDataURL(std(big)), "over 32 KiB decoded")
	assert.Empty(t, AvatarDataURL(std([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))), "SVG can carry script")
	assert.Empty(t, AvatarDataURL(std([]byte("<!DOCTYPE html><html><body>hi</body></html>"))), "HTML is not a picture")
	assert.Empty(t, AvatarDataURL("not base64 at all!"))
	assert.Empty(t, AvatarDataURL(""))
	assert.Empty(t, AvatarDataURL(strings.Repeat("A", 50_000)), "too long before decoding")
}

func TestNormalizeLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"fre": "fr", "fra": "fr", "FR": "fr", "pt-BR": "pt", "ger": "de", "eng": "en", "French": "fr",
		"C.": "", "und": "", "": "", "  ": "", "zz-ZZ-xx": "zz", "1a": "", "e": "",
	} {
		assert.Equal(t, want, NormalizeLanguage(in), in)
	}
}

func TestEffectiveLanguages(t *testing.T) {
	assert.Equal(t, Languages{Audio: "fr", Subtitle: "en"},
		EffectiveLanguages([]string{"fr", "en"}, nil, map[string]string{"audio_languages": "de", "subtitle_languages": " en , fr"}),
		"the column first, else the first code of the preference")
	assert.Equal(t, Languages{}, EffectiveLanguages([]string{" "}, nil, map[string]string{"audio_languages": ""}))
}

// fakeDirectory lists the Evey users and their profiles for the suggestions.
type fakeDirectory struct {
	users    []*user.User
	profiles map[shared.UserID][]*user.Profile
}

func (f *fakeDirectory) List(context.Context) ([]*user.User, error) { return f.users, nil }

func (f *fakeDirectory) GetByUserID(_ context.Context, id shared.UserID) ([]*user.Profile, error) {
	return f.profiles[id], nil
}

func TestListSourceUsers_NormalizesAndSuggests(t *testing.T) {
	h := newHarness(t)
	dir := &fakeDirectory{
		users: []*user.User{
			{ID: "u-alice", Username: "alice"},
			{ID: "u-bob", Username: "Bob"}, {ID: "u-bob2", Username: " BOB "},
			{ID: "u-carol", Username: "Carol"},
		},
		profiles: map[shared.UserID][]*user.Profile{
			"u-alice": {{ID: "pa-main", Name: "Main", IsDefault: true}, {ID: "pa-alice", Name: "ALICE"}},
			"u-carol": {{ID: "pc-kids", Name: "Kids"}, {ID: "pc-main", Name: "Main", IsDefault: true}},
		},
	}
	h.svc.userList, h.svc.profileList = dir, dir
	h.asker.users = []plugin.HistoryUser{
		{ID: "1", Name: " Alice ", AvatarBase64: base64.StdEncoding.EncodeToString(pngBytes),
			AudioLanguage: "fre", SubtitleLanguage: "pt-BR", SubtitleMode: "  Always  "},
		{ID: "2", Name: "bob", AvatarBase64: base64.StdEncoding.EncodeToString([]byte("<svg/>")), AudioLanguage: "C."},
		{ID: "3", Name: "carol", SubtitleMode: strings.Repeat("x", 40)},
		{ID: "4", Name: "dave"},
	}
	users, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	require.Len(t, users, 4)

	a := users[0]
	assert.Equal(t, "Alice", a.Name)
	assert.True(t, strings.HasPrefix(a.AvatarDataURL, "data:image/png;base64,"))
	assert.Equal(t, "fr", a.AudioLanguage)
	assert.Equal(t, "pt", a.SubtitleLanguage)
	assert.Equal(t, "Always", a.SubtitleMode)
	assert.Equal(t, shared.UserID("u-alice"), a.SuggestedUserID)
	assert.Equal(t, shared.ProfileID("pa-alice"), a.SuggestedProfileID, "the profile of the same name")

	b := users[1]
	assert.Empty(t, b.AvatarDataURL, "an SVG is dropped")
	assert.Empty(t, b.AudioLanguage, `"C." is unset`)
	assert.Empty(t, b.SuggestedUserID, "two Evey users of that name: no suggestion")
	assert.Empty(t, b.SuggestedProfileID)

	c := users[2]
	assert.Len(t, c.SubtitleMode, maxSubtitleModeLength)
	assert.Equal(t, shared.UserID("u-carol"), c.SuggestedUserID)
	assert.Equal(t, shared.ProfileID("pc-main"), c.SuggestedProfileID, "else the default profile")

	assert.Empty(t, users[3].SuggestedUserID, "no Evey user of that name")
}

// fakeLanguages is the profiles' languages; it records every write.
type fakeLanguages struct {
	mu         sync.Mutex
	m          map[shared.ProfileID]Languages
	writes     map[shared.ProfileID]Languages
	locked     int
	beforeLock func()
}

func (f *fakeLanguages) ReadLanguages(_ context.Context, id shared.ProfileID, forUpdate bool) (Languages, error) {
	if forUpdate && f.beforeLock != nil {
		f.beforeLock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if forUpdate {
		f.locked++
	}
	return f.m[id], nil
}

func (f *fakeLanguages) WriteLanguages(_ context.Context, id shared.ProfileID, l Languages) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cur := f.m[id]
	if l.Audio != "" {
		cur.Audio = l.Audio
	}
	if l.Subtitle != "" {
		cur.Subtitle = l.Subtitle
	}
	f.m[id] = cur
	f.writes[id] = l
	return nil
}

func (f *fakeLanguages) set(id shared.ProfileID, l Languages) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[id] = l
}

// languageHarness has alice (fre/eng on the source, "de" on her profile) and
// bob (nothing set on the source).
func languageHarness(t *testing.T) (*harness, *fakeLanguages) {
	t.Helper()
	h := newHarness(t)
	langs := &fakeLanguages{m: map[shared.ProfileID]Languages{"p1": {Audio: "de"}}, writes: map[shared.ProfileID]Languages{}}
	h.svc.languages = langs
	h.asker.users = []plugin.HistoryUser{
		{ID: alice.SourceUserID, Name: "Alice", AudioLanguage: "fre", SubtitleLanguage: "eng", SubtitleMode: "Always"},
		{ID: bob.SourceUserID, Name: "Bob"},
	}
	h.movieAt("101", "m1")
	return h, langs
}

func TestPreview_ShowsTheSourceAndProfileLanguages(t *testing.T) {
	h, _ := languageHarness(t)
	pv := h.preview(t, []MappingEntry{alice, bob}, movieFor(alice, "101", true, 0, 1, testNow.Add(-1)))
	require.Len(t, pv.Users, 2)
	a := pv.Users[0]
	assert.Equal(t, Languages{Audio: "fr", Subtitle: "en"}, a.SourceLanguages)
	assert.Equal(t, "Always", a.SourceSubtitleMode)
	assert.Equal(t, Languages{Audio: "de"}, a.ProfileLanguages)
	assert.True(t, a.LanguagesChange)
	b := pv.Users[1]
	assert.Equal(t, Languages{}, b.SourceLanguages)
	assert.False(t, b.LanguagesChange, "nothing set on the source: nothing to change")

	// The same languages already on the profile: no change offered.
	h2, langs2 := languageHarness(t)
	langs2.set("p1", Languages{Audio: "fr", Subtitle: "en"})
	pv2 := h2.preview(t, []MappingEntry{alice})
	assert.False(t, pv2.Users[0].LanguagesChange)

	// Without a language store the preview shows the source's, offers nothing.
	h3, _ := languageHarness(t)
	h3.svc.languages = nil
	pv3 := h3.preview(t, []MappingEntry{alice})
	assert.Equal(t, "fr", pv3.Users[0].SourceLanguages.Audio)
	assert.False(t, pv3.Users[0].LanguagesChange)
}

func TestApply_WritesLanguagesOnlyForTheListedUsers(t *testing.T) {
	h, langs := languageHarness(t)
	carol := MappingEntry{SourceUserID: "src-carol", SourceUserName: "Carol", UserID: "u2", ProfileID: "p2"}
	h.asker.users = append(h.asker.users, plugin.HistoryUser{ID: carol.SourceUserID, Name: "Carol", AudioLanguage: "spa"})
	pv := h.preview(t, []MappingEntry{alice, carol}, movieFor(alice, "101", true, 0, 1, testNow.Add(-1)))
	require.True(t, pv.Users[1].LanguagesChange)

	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, []string{alice.SourceUserID}, "admin")
	require.NoError(t, err)
	assert.Equal(t, map[shared.ProfileID]Languages{"p1": {Audio: "fr", Subtitle: "en"}}, langs.writes, "carol not listed: her profile untouched")
	assert.Equal(t, Languages{Audio: "fr", Subtitle: "en"}, langs.m["p1"])
	assert.Equal(t, 1, langs.locked, "the profile locked before the write")
	assert.True(t, h.states.get("p1", "m1").Completed, "the history is written with it")

	// Not listed: nothing written.
	h2, langs2 := languageHarness(t)
	pv2 := h2.preview(t, []MappingEntry{alice})
	_, err = h2.svc.Apply(context.Background(), testPlugin, testSource, pv2.ID, nil, nil, "admin")
	require.NoError(t, err)
	assert.Empty(t, langs2.writes)
	assert.Zero(t, langs2.locked)
}

func TestApply_LanguagesOfAUserWithoutAChangeAreRefused(t *testing.T) {
	h, langs := languageHarness(t)
	pv := h.preview(t, []MappingEntry{alice, bob}, movieFor(alice, "101", true, 0, 1, testNow.Add(-1)))
	for name, tc := range map[string]struct{ excluded, listed []string }{
		"listed but excluded":   {excluded: []string{alice.SourceUserID}, listed: []string{alice.SourceUserID}},
		"no language change":    {listed: []string{bob.SourceUserID}},
		"not a user of the run": {listed: []string{"src-nobody"}},
	} {
		_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, tc.excluded, tc.listed, "admin")
		var le *LanguagesError
		require.ErrorAs(t, err, &le, name)
		assert.Empty(t, langs.writes, name)
		assert.Zero(t, h.states.writes, name)
	}
}

func TestApply_LanguagesChangedSinceThePreviewRefuseEverything(t *testing.T) {
	h, langs := languageHarness(t)
	pv := h.preview(t, []MappingEntry{alice}, movieFor(alice, "101", true, 0, 1, testNow.Add(-1)))
	langs.beforeLock = func() { langs.set("p1", Languages{Audio: "it"}) }
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, []string{alice.SourceUserID}, "admin")
	require.ErrorIs(t, err, ErrPreviewStale)
	assert.Empty(t, langs.writes)
	assert.Zero(t, h.states.writes, "no watch row either")
	rep, _ := h.store.GetReport(context.Background(), testPlugin, testSource)
	assert.Nil(t, rep)
}

func TestApply_TwoSourceUsersOnOneProfileWithOtherLanguagesAreRefused(t *testing.T) {
	h, langs := languageHarness(t)
	alt := MappingEntry{SourceUserID: "src-alt", SourceUserName: "Alt", UserID: "u1", ProfileID: "p1"}
	h.asker.users = append(h.asker.users, plugin.HistoryUser{ID: alt.SourceUserID, Name: "Alt", AudioLanguage: "ita"})
	pv := h.preview(t, []MappingEntry{alice, alt})
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, nil, []string{alice.SourceUserID, alt.SourceUserID}, "admin")
	var le *LanguagesError
	require.ErrorAs(t, err, &le)
	assert.Equal(t, alt.SourceUserID, le.SourceUserID)
	assert.Empty(t, langs.writes)
}
