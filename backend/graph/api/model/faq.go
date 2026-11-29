package model

import (
	"context"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
)

// FAQCategoryFrom returns a gql category from category
func FAQCategoryFrom(ctx context.Context, i *common.FAQCategory) *FAQCategory {
	languages := user.LanguagesFrom(ctx)

	return &FAQCategory{
		ID:    i.ID.String(),
		Title: i.Title.Get(languages),
	}
}

// QuestionFrom returns a gql question from question
func QuestionFrom(ctx context.Context, i *common.Question) *Question {
	languages := user.LanguagesFrom(ctx)

	return &Question{
		ID: i.ID.String(),
		Category: &FAQCategory{
			ID: i.CategoryID.String(),
		},
		Question: i.Question.Get(languages),
		Answer:   i.Answer.Get(languages),
	}
}
