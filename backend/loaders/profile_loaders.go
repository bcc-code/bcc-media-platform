package loaders

import (
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/google/uuid"
)

// ProfileLoaders contains loaders per profile
type ProfileLoaders struct {
	ProgressLoader                     *Loader[int, *common.Progress]
	TaskCompletedLoader                *Loader[uuid.UUID, *uuid.UUID]
	TaskAlternativesAnswersCountLoader *Loader[uuid.UUID, *common.AlternativesTasksProgress]
	AchievementAchievedAtLoader        *Loader[uuid.UUID, *common.Achieved]
	GetSelectedAlternativesLoader      *Loader[uuid.UUID, *common.SelectedAlternatives]

	SeasonDefaultEpisodeLoader *Loader[int, *common.Mapping[int, int]]
	ShowDefaultEpisodeLoader   *Loader[int, *common.Mapping[int, int]]

	MediaProgressLoader *Loader[uuid.UUID, *common.MediaProgress]

	TopicDefaultLessonLoader *Loader[uuid.UUID, *common.Mapping[uuid.UUID, uuid.UUID]]
}

// ClearAll clears the cache of every loader in the set
func (pl *ProfileLoaders) ClearAll() {
	pl.ProgressLoader.ClearAll()
	pl.TaskCompletedLoader.ClearAll()
	pl.TaskAlternativesAnswersCountLoader.ClearAll()
	pl.AchievementAchievedAtLoader.ClearAll()
	pl.GetSelectedAlternativesLoader.ClearAll()
	pl.SeasonDefaultEpisodeLoader.ClearAll()
	pl.ShowDefaultEpisodeLoader.ClearAll()
	pl.MediaProgressLoader.ClearAll()
	pl.TopicDefaultLessonLoader.ClearAll()
}
