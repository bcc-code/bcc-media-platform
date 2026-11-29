package model

import (
	"context"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/user"
)

// LessonFrom returns a lesson from studies.Lesson
func LessonFrom(ctx context.Context, lesson *common.Lesson) *Lesson {
	languages := user.LanguagesFrom(ctx)

	id := lesson.ID.String()
	title := lesson.Title.Get(languages)

	return &Lesson{
		ID:               id,
		Title:            title,
		Description:      lesson.Description.Get(languages),
		IntroScreenCode:  lesson.IntroScreenCode.Ptr(),
		ShowDiscoverPage: lesson.ShowDiscover,
		Topic: &StudyTopic{
			ID: lesson.TopicID.String(),
		},
	}
}
