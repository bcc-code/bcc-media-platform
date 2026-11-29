package graph

import (
	"reflect"
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/cursors"
	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/stretchr/testify/assert"
)

func TestPaginationModelsHavePagingFields(t *testing.T) {
	want := map[string]reflect.Kind{
		"Total": reflect.Int, "First": reflect.Int, "Offset": reflect.Int,
		"Cursor": reflect.String, "NextCursor": reflect.String,
		"HasNext": reflect.Bool, "HasPrevious": reflect.Bool, "Items": reflect.Slice,
	}
	for _, m := range []model.Pagination{
		model.AchievementGroupPagination{}, model.AchievementPagination{}, model.ContributionsPagination{},
		model.EpisodePagination{}, model.FAQCategoryPagination{}, model.LessonPagination{},
		model.LinkPagination{}, model.PlaylistItemPagination{}, model.QuestionPagination{},
		model.SeasonPagination{}, model.SectionItemPagination{}, model.SectionPagination{},
		model.SurveyQuestionPagination{}, model.TaskPagination{}, model.UserCollectionEntryPagination{},
	} {
		rt := reflect.TypeOf(m)
		for name, kind := range want {
			f, ok := rt.FieldByName(name)
			if assert.True(t, ok, "%s.%s missing", rt.Name(), name) {
				assert.Equal(t, kind, f.Type.Kind(), "%s.%s", rt.Name(), name)
			}
		}
	}
}

func TestNewPagination(t *testing.T) {
	ids := []int{1, 2, 3, 4, 5}
	first, offset := 2, 1
	page := utils.Paginate(ids, &first, &offset, nil, cursors.ParseOrDefaultOffsetCursor(nil))
	items := []*model.Season{{ID: "2"}, {ID: "3"}}

	p := newPagination[model.SeasonPagination](page, items)

	assert.Equal(t, 5, p.Total)
	assert.Equal(t, 2, p.First)
	assert.Equal(t, 1, p.Offset)
	assert.Equal(t, page.Cursor.Encode(), p.Cursor)
	assert.Equal(t, page.NextCursor.Encode(), p.NextCursor)
	assert.True(t, p.HasNext)
	assert.True(t, p.HasPrevious)
	assert.Equal(t, items, p.Items)
}
