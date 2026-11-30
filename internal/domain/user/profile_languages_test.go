package user_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/eveyproject/evey/internal/domain/user"
)

func TestParseLanguageList(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][]string{
		"fr":            {"fr"},
		" fr , en ,fr,": {"fr", "en"},
		"":              nil,
		" , ":           nil,
	} {
		if got := user.ParseLanguageList(in); !slices.Equal(got, want) {
			t.Errorf("ParseLanguageList(%q) = %v, want %v", in, got, want)
		}
	}
}

// A language written as a preference lands on its column and nowhere else;
// any other key is left to the map.
func TestSetLanguagePreference(t *testing.T) {
	t.Parallel()
	p := &user.Profile{Preferences: map[string]string{"audio_languages": "it", "theme": "dark"}}
	if !p.SetLanguagePreference(user.PrefKeyAudioLanguages, "fr,en") {
		t.Fatal("audio_languages is a language key")
	}
	if !slices.Equal(p.AudioLanguages, []string{"fr", "en"}) {
		t.Errorf("audio column = %v", p.AudioLanguages)
	}
	if _, inMap := p.Preferences["audio_languages"]; inMap {
		t.Error("the map kept a copy")
	}
	if !p.SetLanguagePreference(user.PrefKeySubtitleLanguages, "en") || !slices.Equal(p.SubtitleLanguages, []string{"en"}) {
		t.Errorf("subtitle column = %v", p.SubtitleLanguages)
	}
	if !p.SetLanguagePreference(user.PrefKeyAudioLanguages, "") || len(p.AudioLanguages) != 0 {
		t.Errorf("an empty value clears the column: %v", p.AudioLanguages)
	}
	if p.SetLanguagePreference("theme", "light") || p.Preferences["theme"] != "dark" {
		t.Error("a key other than a language one is not handled here")
	}
}

// What clients read: the stored map, with the columns under the language keys
// and nothing a stale map key says.
func TestPreferenceView(t *testing.T) {
	t.Parallel()
	p := &user.Profile{
		Preferences:    map[string]string{"theme": "dark", "subtitle_languages": "it"},
		AudioLanguages: []string{"fr", "en"},
	}
	want := map[string]string{"theme": "dark", "audio_languages": "fr,en"}
	if got := p.PreferenceView(); !maps.Equal(got, want) {
		t.Errorf("PreferenceView() = %v, want %v", got, want)
	}
	view := p.PreferenceView()
	view["theme"] = "changed"
	if p.Preferences["theme"] != "dark" {
		t.Error("the view is a copy")
	}
}

func TestWithProfilePreferences_MovesTheLanguages(t *testing.T) {
	t.Parallel()
	in := map[string]string{"audio_languages": "de", "subtitle_languages": "en", "theme": "light"}
	p, err := user.NewProfile("prf-1", "usr-1", "Second", user.WithProfilePreferences(in))
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if !slices.Equal(p.AudioLanguages, []string{"de"}) || !slices.Equal(p.SubtitleLanguages, []string{"en"}) {
		t.Errorf("columns = %v / %v", p.AudioLanguages, p.SubtitleLanguages)
	}
	if !maps.Equal(p.Preferences, map[string]string{"theme": "light"}) {
		t.Errorf("map = %v", p.Preferences)
	}
	if in["audio_languages"] != "de" {
		t.Error("the caller's map is left alone")
	}
}
