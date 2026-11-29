package model

import (
	"context"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
)

func PersonFrom(ctx context.Context, item *common.Person) *Person {
	languages := user.LanguagesFrom(ctx)

	return &Person{
		ID:    item.ID.String(),
		Name:  item.Name,
		Image: item.Images.GetDefault(languages, common.ImageStyleDefault),
	}
}

func PersonSectionItemFrom(ctx context.Context, item *common.Person, sort int, style common.ImageStyle) *SectionItem {
	languages := user.LanguagesFrom(ctx)

	return &SectionItem{
		ID:    item.ID.String(),
		Sort:  sort,
		Title: item.Name,
		Image: item.Images.GetDefault(languages, style),
		Item:  PersonFrom(ctx, item),
	}
}
