package fakes

import (
	"context"
	"path/filepath"

	"github.com/eveyproject/evey/internal/domain/library"
)

type FakeFileScanner struct {
	Results map[string][]library.ScannedFile
	// ParsedTitles lets a test pre-seed the title the scanner would
	// derive from a given file path - used by the orphan title-heal pass.
	// Keys are file paths, values are the parsed title. Missing keys fall
	// back to "" (which the heal pass treats as "no signal, skip item").
	ParsedTitles map[string]string
	// Placements pre-seeds PlaceEpisode by file path. A missing path is read
	// as a file sitting in its show's folder, with no show stated.
	Placements map[string]library.EpisodePlacement
	// ExistingPaths marks which paths FileExists reports as present. Default
	// (nil) → false, so a fingerprint match is treated as a genuine move (old
	// file gone); a test sets a path true to simulate a size+mtime collision.
	ExistingPaths map[string]bool
	Err           error
	// OnScan, when set, is told every path Scan is asked for: a test can see
	// that a scan ran (and for which folder) without a result to look at.
	OnScan func(path string)
}

func NewFakeFileScanner() *FakeFileScanner {
	return &FakeFileScanner{
		Results:      make(map[string][]library.ScannedFile),
		ParsedTitles: make(map[string]string),
	}
}

func (s *FakeFileScanner) Scan(_ context.Context, path string) ([]library.ScannedFile, error) {
	if s.OnScan != nil {
		s.OnScan(path)
	}
	if s.Err != nil {
		return nil, s.Err
	}
	return s.Results[path], nil
}

func (s *FakeFileScanner) ParseTitle(path string) string {
	return s.ParsedTitles[path]
}

func (s *FakeFileScanner) PlaceEpisode(path string) library.EpisodePlacement {
	if p, ok := s.Placements[path]; ok {
		return p
	}
	return library.EpisodePlacement{ShowFolder: filepath.Dir(path)}
}

func (s *FakeFileScanner) RetitleEpisode(string, string) []string {
	return nil
}

func (s *FakeFileScanner) FileExists(path string) bool {
	return s.ExistingPaths[path]
}
