// Package mbid checks MusicBrainz identifiers. Every MusicBrainz entity
// (release group, release, recording, artist) is named by a UUID; the type of
// entity is never in the id itself, only in where it was read from.
package mbid

import "strings"

// Valid reports whether s is a MusicBrainz id as MusicBrainz writes it: a
// lowercase UUID, 8-4-4-4-12 hexadecimal digits.
func Valid(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
	}
	return true
}

// Normalize returns the id a file tag holds in MusicBrainz's form, or "" when
// it is not one. Taggers write the id as MusicBrainz serves it, but some keep
// surrounding blanks or upper-case it.
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !Valid(s) {
		return ""
	}
	return s
}
