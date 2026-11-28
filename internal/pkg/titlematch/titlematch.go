// Package titlematch compares artist names and album titles coming from
// different sources (file tags, iTunes, MusicBrainz).
//
// It exists for a precise reason: an artwork fetcher that does not check that
// the result matches what it asked for serves the cover of another album. It
// happened in prod - iTunes' full-text search falls back to the artist's most
// popular album when the requested title is not indexed, and two Neon Harbor
// albums ended up with the cover of Mixed Signals. The comparison must
// therefore be strict on substance and tolerant on form.
package titlematch

import (
	"strings"
	"unicode"
)

// Equivalent says whether two labels designate the same thing. It accepts
// equality after normalisation, or one title contained in the other on a word
// boundary - enough to absorb edition suffixes present on one side only
// ("Song Of The Valley" vs "Song Of The Valley (Remastered 2025)"), without
// ever bringing together two truly different titles ("From Nowhere" and
// "Hybrid Theory" do not contain each other).
func Equivalent(a, b string) bool {
	na, nb := Normalize(a), Normalize(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	return strings.HasPrefix(na, nb+" ") || strings.HasPrefix(nb, na+" ")
}

// SameName says whether two names are the same one after normalisation, and
// nothing looser. An artist name takes no edition suffix: "Prince" is not
// "Prince Royce", and letting the word-boundary tolerance of Equivalent in
// here served one artist the other's album art.
func SameName(a, b string) bool {
	na, nb := Normalize(a), Normalize(b)
	return na != "" && na == nb
}

// Normalize reduces a label to a comparable form: lowercase, accents folded,
// punctuation turned into a word separator, whitespace normalised.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := true
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(foldAccent(r))
			prevSpace = false
		default:
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// Explicit table rather than an index computation: accented characters take
// several bytes in UTF-8, so walking a "with accents" string and a "without
// accents" string in parallel is wrong from the first character.
var accentFolds = map[rune]rune{
	'à': 'a', 'á': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'å': 'a', 'æ': 'a',
	'ç': 'c',
	'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e',
	'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i',
	'ñ': 'n',
	'ò': 'o', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o', 'ø': 'o',
	'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u',
	'ý': 'y', 'ÿ': 'y',
}

func foldAccent(r rune) rune {
	if plain, ok := accentFolds[r]; ok {
		return plain
	}
	return r
}
