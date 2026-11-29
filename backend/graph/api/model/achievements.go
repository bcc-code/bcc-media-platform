package model

import (
	"context"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
)

// AchievementFrom returns an Achievement from common.Achievement
func AchievementFrom(ctx context.Context, i *common.Achievement) *Achievement {
	languages := user.LanguagesFrom(ctx)

	var group *AchievementGroup
	if i.GroupID.Valid {
		group = &AchievementGroup{
			ID: i.GroupID.UUID.String(),
		}
	}

	return &Achievement{
		ID:          i.ID.String(),
		Title:       i.Title.Get(languages),
		Description: i.Description.GetValueOrNil(languages),
		Image:       i.Images.Get(languages).Ptr(),
		Group:       group,
	}
}

// AchievementGroupFrom returns an Achievement from common.Achievement
func AchievementGroupFrom(ctx context.Context, i *common.AchievementGroup) *AchievementGroup {
	languages := user.LanguagesFrom(ctx)

	return &AchievementGroup{
		ID:    i.ID.String(),
		Title: i.Title.Get(languages),
	}
}
