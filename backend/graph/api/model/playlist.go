package model

import (
	"context"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
)

// PlaylistFrom returns a playlist from common
func PlaylistFrom(ctx context.Context, item *common.Playlist) *Playlist {
	languages := user.LanguagesFrom(ctx)

	return &Playlist{
		ID:          item.ID.String(),
		Title:       item.Title.Get(languages),
		Description: item.Description.GetValueOrNil(languages),
	}
}

// PlaylistSectionItemFrom returns a section item for a playlist
func PlaylistSectionItemFrom(ctx context.Context, item *common.Playlist, sort int, style common.ImageStyle) *SectionItem {
	languages := user.LanguagesFrom(ctx)

	return &SectionItem{
		ID:          item.ID.String(),
		Title:       item.Title.Get(languages),
		Description: item.Description.Get(languages),
		Image:       item.Images.GetDefault(languages, style),
		Item:        PlaylistFrom(ctx, item),
		Sort:        sort,
	}
}
