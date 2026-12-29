package scanindex_test

import (
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/pkg/scanindex"
)

// A row is the linked file's own only when it carries the link's size and
// date AND the incoming content hash.
func TestIndex_RecordedAsLink(t *testing.T) {
	linkMod := time.Unix(1_700_000_000, 0).UTC()
	idx := scanindex.New([]scanindex.Summary{{ID: "a", Path: "/m/a.mp3", Size: 40, ModTime: linkMod, Hash: "h1"}})
	cases := []struct {
		name string
		path string
		size int64
		mod  time.Time
		hash string
		want bool
	}{
		{"the link's size and date, the same content", "/m/a.mp3", 40, linkMod, "h1", true},
		{"another content behind the link", "/m/a.mp3", 40, linkMod, "h2", false},
		{"another size", "/m/a.mp3", 41, linkMod, "h1", false},
		{"another date", "/m/a.mp3", 40, linkMod.Add(time.Minute), "h1", false},
		{"a plain file", "/m/a.mp3", 40, time.Time{}, "h1", false},
		{"no hash", "/m/a.mp3", 40, linkMod, "", false},
		{"no row at the path", "/m/b.mp3", 40, linkMod, "h1", false},
	}
	for _, c := range cases {
		id, ok := idx.RecordedAsLink(c.path, c.size, c.mod, c.hash)
		if ok != c.want || (ok && id != "a") {
			t.Errorf("%s: got (%q, %v), want %v", c.name, id, ok, c.want)
		}
	}
}
