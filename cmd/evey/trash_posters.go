package main

import (
	"context"
	"os"
	"sort"

	domainmeta "github.com/eveyproject/evey/internal/domain/metadata"
)

// trashPosterDir holds the poster copies of trashed files, beside the
// artwork store.
const trashPosterDir = "/data/trash-posters"

// artworkPosterFinder reads a media item's poster from the artwork store,
// for the record the trash keeps of a file.
type artworkPosterFinder struct {
	artwork domainmeta.ArtworkQueryRepo
}

// PosterOf returns the first poster of the item: its file when the server
// holds one on disk, and the address its provider serves it at.
func (f artworkPosterFinder) PosterOf(ctx context.Context, mediaItemID string) (localPath, sourceURL string) {
	records, err := f.artwork.GetByMediaItem(ctx, mediaItemID)
	if err != nil {
		return "", ""
	}
	var posters []*domainmeta.ArtworkRecord
	for _, rec := range records {
		if rec != nil && rec.Type == "poster" {
			posters = append(posters, rec)
		}
	}
	sort.SliceStable(posters, func(i, j int) bool { return posters[i].SortOrder < posters[j].SortOrder })
	for _, rec := range posters {
		if sourceURL == "" && rec.SourceURL != nil {
			sourceURL = *rec.SourceURL
		}
		if localPath == "" && rec.LocalPath != nil && *rec.LocalPath != "" {
			if info, statErr := os.Stat(*rec.LocalPath); statErr == nil && info.Mode().IsRegular() {
				localPath = *rec.LocalPath
			}
		}
	}
	return localPath, sourceURL
}
