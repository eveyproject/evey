package library

import "strings"

// SeriesFiles sums up the episode files of one series: where they live and
// how much of them there is. Two entries of the same show are told apart by it.
type SeriesFiles struct {
	// Folder is the deepest folder that holds every episode file.
	Folder string
	// Seasons counts the seasons that have at least one episode file.
	Seasons int
	// Episodes counts the episodes that have a file.
	Episodes int
	// Size is the bytes of all episode files.
	Size int64
}

// CommonFolder returns the deepest folder holding both paths. Fed the
// bytewise smallest and largest path of a set, it answers for the whole set:
// every path in between shares their common prefix. The prefix is cut at a
// separator so a sibling folder that merely starts with the same name is
// never mistaken for the parent.
func CommonFolder(minPath, maxPath string) string {
	n := 0
	for n < len(minPath) && n < len(maxPath) && minPath[n] == maxPath[n] {
		n++
	}
	cut := strings.LastIndexByte(minPath[:n], '/')
	switch {
	case cut < 0:
		return ""
	case cut == 0:
		return "/"
	}
	return minPath[:cut]
}
