package graph

import (
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/stretchr/testify/assert"
)

func TestParseItemPageCode(t *testing.T) {
	const personID = "6f1c2b0e-3a4d-4e5f-8a9b-0c1d2e3f4a5b"
	cases := []struct {
		code string
		ref  itemPageRef
		ok   bool
	}{
		{"show-12", itemPageRef{itemPageShow, "12"}, true},
		{"event-7", itemPageRef{itemPageEvent, "7"}, true},
		{"person-" + personID, itemPageRef{itemPagePerson, personID}, true},
		{"playlist-" + personID, itemPageRef{itemPagePlaylist, personID}, true},
		{"show-highlights", itemPageRef{}, false},
		{"person-12", itemPageRef{}, false},
		{"c-12", itemPageRef{itemPageCollection, "12"}, true},
		{"c-abc", itemPageRef{}, false},
		{"frontpage", itemPageRef{}, false},
	}
	for _, c := range cases {
		ref, ok := parseItemPageCode(c.code)
		assert.Equal(t, c.ok, ok, c.code)
		if c.ok {
			assert.Equal(t, c.ref, ref, c.code)
			assert.Equal(t, c.code, ref.code())
		}
	}
}

func TestItemPageSections(t *testing.T) {
	show := itemPageSections(itemPageRef{itemPageShow, "12"})
	assert.IsType(t, &model.PageDetailsSection{}, show[0])
	assert.IsType(t, &model.ActionsSection{}, show[1])
	assert.IsType(t, &model.ShowListSection{}, show[2])
	assert.Equal(t, "show-12:items", show[2].GetID())

	event := itemPageSections(itemPageRef{itemPageEvent, "7"})
	assert.IsType(t, &model.CalendarEntriesSection{}, event[2])

	s, ok := itemPageSection("show-12:actions")
	assert.True(t, ok)
	assert.IsType(t, &model.ActionsSection{}, s)

	_, ok = itemPageSection("show-12:other")
	assert.False(t, ok)

	col := itemPageSections(itemPageRef{itemPageCollection, "5"})
	assert.Len(t, col, 1)
	assert.Equal(t, "c-5", col[0].GetID())

	ref, part, ok := parseItemSectionID("c-5")
	assert.True(t, ok)
	assert.Equal(t, itemPageRef{itemPageCollection, "5"}, ref)
	assert.Equal(t, itemSectionItems, part)

	_, ok = itemPageSection("c-5:items")
	assert.False(t, ok)
}

func TestItemPageHeaderImageStyle(t *testing.T) {
	assert.Equal(t, model.ImageStylePoster, *itemPageHeaderImageStyle(itemPageShow))
	assert.Equal(t, model.ImageStyleAvatar, *itemPageHeaderImageStyle(itemPagePerson))
	assert.Equal(t, model.ImageStyleSquareCover, *itemPageHeaderImageStyle(itemPagePlaylist))
	assert.Equal(t, model.ImageStyleWideCover, *itemPageHeaderImageStyle(itemPageEvent))
	assert.Nil(t, itemPageHeaderImageStyle(itemPageCollection))
}
