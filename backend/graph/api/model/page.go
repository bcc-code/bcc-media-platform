package model

import (
	"context"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"strconv"
)

// PageFrom converts common.Page to Page
func PageFrom(ctx context.Context, p *common.Page) *Page {
	languages := user.LanguagesFrom(ctx)

	return &Page{
		ID:          strconv.Itoa(p.ID),
		Code:        p.Code,
		Title:       p.Title.Get(languages),
		Description: p.Description.GetValueOrNil(languages),
	}
}

// PageSectionItemFrom returns a SectionItem from common.Page
func PageSectionItemFrom(ctx context.Context, p *common.Page, sort int, sectionStyle string) *SectionItem {
	languages := user.LanguagesFrom(ctx)

	page := PageFrom(ctx, p)

	img := p.Images.GetDefault(languages, sectionStyle)

	return &SectionItem{
		ID:    page.ID,
		Title: page.Title,
		Image: img,
		Item:  page,
		Sort:  sort,
	}
}
