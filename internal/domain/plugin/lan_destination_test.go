package plugin

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeLanInjectTemplate(t *testing.T) {
	ok := map[string]string{
		"":                             "{key}",
		"   ":                          "{key}",
		"{key}":                        "{key}",
		` MediaBrowser Token="{key}" `: `MediaBrowser Token="{key}"`,
		"Bearer {key}":                 "Bearer {key}",
	}
	for in, want := range ok {
		got, err := NormalizeLanInjectTemplate(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"Bearer",
		"{key}{key}",
		"{KEY}",
		"a\r\nX-Injected: 1 {key}",
		"tab\t{key}",
		"nul\x00{key}",
		"del\x7f{key}",
		"é {key}",
		strings.Repeat("a", MaxLanInjectTemplateLen) + "{key}",
	}
	for _, in := range bad {
		if _, err := NormalizeLanInjectTemplate(in); !errors.Is(err, ErrLanInvalidTemplate) {
			t.Errorf("%q: want ErrLanInvalidTemplate, got %v", in, err)
		}
	}
}

func TestLanDestinationInjectValue(t *testing.T) {
	d := &LanDestination{}
	if got := d.InjectValue("k"); got != "k" {
		t.Fatalf("empty template: %q", got)
	}
	d.InjectTemplate = `MediaBrowser Token="{key}"`
	if got := d.InjectValue("secret"); got != `MediaBrowser Token="secret"` {
		t.Fatalf("got %q", got)
	}
	// A key that itself holds the placeholder is not expanded twice.
	if got := d.InjectValue("{key}"); got != `MediaBrowser Token="{key}"` {
		t.Fatalf("got %q", got)
	}
}
