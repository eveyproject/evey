package library_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/eveyproject/evey/internal/domain/library"
)

func TestCommonFolder(t *testing.T) {
	cases := []struct {
		name     string
		min, max string
		want     string
	}{
		{"single file", "/media/Show/S01/e1.mkv", "/media/Show/S01/e1.mkv", "/media/Show/S01"},
		{"one season", "/media/Show/S01/e1.mkv", "/media/Show/S01/e2.mkv", "/media/Show/S01"},
		{"two seasons", "/media/Show/Season 1/e1.mkv", "/media/Show/Season 2/e1.mkv", "/media/Show"},
		{"sibling folders sharing a name prefix", "/media/Show 2/e1.mkv", "/media/Show/e1.mkv", "/media"},
		{"file names sharing a prefix", "/media/Show/e1.mkv", "/media/Show/e10.mkv", "/media/Show"},
		{"nothing common beyond the root", "/a/e1.mkv", "/b/e1.mkv", "/"},
		{"files at the root", "/e1.mkv", "/e2.mkv", "/"},
		{"relative paths with nothing common", "a/e1.mkv", "b/e1.mkv", ""},
		{"empty", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, library.CommonFolder(tc.min, tc.max))
		})
	}
}
