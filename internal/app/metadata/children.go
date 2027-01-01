package metadata

import (
	"context"

	"github.com/eveyproject/evey/internal/domain/library"
)

// childrenPage is the largest page the repository serves: a List without a
// limit stops there too, silently.
const childrenPage = 500

type mediaItemLister interface {
	List(ctx context.Context, filter library.ListMediaItemsFilter) ([]*library.MediaItem, error)
}

// listChildren returns every child of parentID, of one type when kind is set.
// A daily show's season holds more episodes than one page.
func listChildren(ctx context.Context, repo mediaItemLister, parentID string, kind library.MediaItemType) ([]*library.MediaItem, error) {
	filter := library.ListMediaItemsFilter{ParentID: &parentID, Limit: childrenPage, KeysetByID: true}
	if kind != "" {
		k := string(kind)
		filter.Type = &k
	}
	var all []*library.MediaItem
	for {
		page, err := repo.List(ctx, filter)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < childrenPage {
			return all, nil
		}
		filter.AfterID = string(page[len(page)-1].ID)
	}
}
