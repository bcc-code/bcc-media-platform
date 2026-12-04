package graph

import (
	"context"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/cursors"
	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/bcc-code/bcc-media-platform/backend/items/collection"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
)

func getSectionItemsForCollectionPage(ctx context.Context, r *Resolver, collectionId int, first, offset *int, cursor *string) (*model.SectionItemPagination, error) {
	ls := r.GetLoaders()

	col, err := ls.CollectionLoader.Get(ctx, collectionId)
	if err != nil {
		return nil, err
	}

	randomizedCursor := cursors.ParseOrDefaultRandomizedCursor(cursor)

	entries, err := r.GetCollectionEntries(ctx, collectionId, randomizedCursor)
	if err != nil {
		return nil, err
	}

	pagination := utils.Paginate[collection.Entry, *cursors.RandomizedCursor](entries, first, offset, nil, randomizedCursor)

	preloadEntryLoaders(ctx, ls, pagination.Items)
	preloadFilteredEntryLoaders(ctx, r.GetFilteredLoaders(ctx), pagination.Items)

	items, err := mapCollectionEntriesToSectionItems(ctx, ls, pagination.Items, common.ImageStyleDefault, col.NumberInTitles)
	if err != nil {
		return nil, err
	}

	return sectionItemPagination(&pagination, items), nil
}
