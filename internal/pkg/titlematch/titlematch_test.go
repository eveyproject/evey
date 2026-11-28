package titlematch_test

import (
	"testing"

	"github.com/eveyproject/evey/internal/pkg/titlematch"
)

func TestEquivalent(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", "From Nowhere", "From Nowhere", true},
		{"case", "from nowhere", "FROM NOWHERE", true},
		{"punctuation", "song of the valley!", "Song of the Valley", true},
		{"accents", "Cœur de pirate", "coeur de pirate", false}, // œ is not folded, see accentFolds
		{"simple accents", "Éxité", "exite", true},
		{"edition suffix on the right", "Song Of The Valley", "Song Of The Valley (Remastered 2025)", true},
		{"edition suffix on the left", "Song Of The Valley (Remastered 2025)", "Song Of The Valley", true},
		{"separator dash", "From Nowhere - Deluxe", "From Nowhere", true},

		// The case that matters: two really different albums by the same artist
		// must NEVER be matched, otherwise the featured album's cover is served
		// again.
		{"different albums", "From Nowhere", "Mixed Signals", false},
		{"different albums with edition", "From Nowhere", "Mixed Signals (Deluxe Edition)", false},
		{"prefix without word boundary", "Meteora", "Meteorafoo", false},
		{"empty on the left", "", "From Nowhere", false},
		{"empty on the right", "From Nowhere", "", false},
		{"punctuation only", "!!!", "???", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := titlematch.Equivalent(tc.a, tc.b); got != tc.want {
				t.Errorf("Equivalent(%q, %q) = %v, attendu %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestEquivalentIsSymmetric(t *testing.T) {
	pairs := [][2]string{
		{"From Nowhere", "From Nowhere (Deluxe Edition)"},
		{"From Nowhere", "Mixed Signals"},
		{"Meteora", "Meteora"},
	}
	for _, p := range pairs {
		if titlematch.Equivalent(p[0], p[1]) != titlematch.Equivalent(p[1], p[0]) {
			t.Errorf("asymmetry on (%q, %q)", p[0], p[1])
		}
	}
}

func TestNormalize(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"  From   Nowhere  ", "from nowhere"},
		{"Song Of The Valley (Remastered 2025)", "song of the valley remastered 2025"},
		{"AC/DC", "ac dc"},
		{"", ""},
		{"...", ""},
	} {
		if got := titlematch.Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q) = %q, attendu %q", tc.in, got, tc.want)
		}
	}
}

// An artist name has no edition suffix: Equivalent's word-boundary tolerance
// matched "Prince" with "Prince Royce", and one's cover served the other's
// album.
func TestSameName(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", "Neon Harbor", "Neon Harbor", true},
		{"case and punctuation", "neon-harbor", "Neon Harbor", true},
		{"simple accents", "Éxité", "exite", true},
		{"word prefix", "Prince", "Prince Royce", false},
		{"word prefix reversed", "Prince Royce", "Prince", false},
		{"suffix in parentheses", "Neon Harbor", "Neon Harbor (Live)", false},
		{"empty", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := titlematch.SameName(tc.a, tc.b); got != tc.want {
				t.Errorf("SameName(%q, %q) = %v, attendu %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
