package sqlc

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	null_v4 "gopkg.in/guregu/null.v4"
)

// Both mappers must produce the same episode from the same data, with every field set.
func TestListAndGetEpisodeMappersAgree(t *testing.T) {
	q := &Queries{}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	nraw := func(s string) pqtype.NullRawMessage { return pqtype.NullRawMessage{RawMessage: raw(s), Valid: true} }
	images := `[{"style":"default","language":"no","filename_disk":"img.jpg"}]`

	get := getEpisodesRow{
		ID:                    1,
		Uuid:                  uuid.MustParse("6f1c7f0e-8f5d-4a4f-9a3e-4d1f2b3c4d5e"),
		MediaitemID:           uuid.NullUUID{UUID: uuid.MustParse("7f1c7f0e-8f5d-4a4f-9a3e-4d1f2b3c4d5e"), Valid: true},
		Status:                "published",
		LegacyID:              null_v4.IntFrom(2),
		LegacyProgramID:       null_v4.IntFrom(3),
		ImageFileName:         null_v4.StringFrom("file.jpg"),
		SeasonID:              null_v4.IntFrom(4),
		Type:                  "episode",
		EpisodeNumber:         null_v4.IntFrom(5),
		PublicTitle:           null_v4.StringFrom("public"),
		NumberInTitle:         sql.NullBool{Bool: true, Valid: true},
		PreventPublicIndexing: true,
		PublishDateInTitle:    true,
		AvailableFrom:         at,
		AvailableTo:           at.Add(time.Hour),
		AssetID:               null_v4.IntFrom(6),
		Assets:                raw(`{"no":7}`),
		PublishedAt:           at,
		ProductionDate:        at,
		Images:                raw(images),
		OriginalTitle:         null_v4.StringFrom("title"),
		OriginalDescription:   null_v4.StringFrom("description"),
		Title:                 raw(`{"en":"title en"}`),
		Description:           raw(`{"en":"description en"}`),
		ExtraDescription:      nraw(`{"en":"extra en"}`),
		TagIds:                []int32{8, 9},
		Duration:              null_v4.IntFrom(10),
		AssetDateUpdated:      null_v4.TimeFrom(at),
		Agerating:             "A",
		Audience:              null_v4.StringFrom("audience"),
		ContentType:           null_v4.StringFrom("type"),
		CopyrightHolderID:     uuid.NullUUID{UUID: uuid.MustParse("8f1c7f0e-8f5d-4a4f-9a3e-4d1f2b3c4d5e"), Valid: true},
		OverrideUrl:           null_v4.StringFrom("https://example.com/override"),
	}
	list := listEpisodesRow{
		ID:                    get.ID,
		Uuid:                  get.Uuid,
		MediaitemID:           get.MediaitemID,
		Status:                get.Status,
		LegacyID:              get.LegacyID,
		LegacyProgramID:       get.LegacyProgramID,
		ImageFileName:         get.ImageFileName,
		SeasonID:              get.SeasonID,
		Type:                  get.Type,
		EpisodeNumber:         get.EpisodeNumber,
		PublicTitle:           get.PublicTitle,
		NumberInTitle:         get.NumberInTitle,
		PreventPublicIndexing: get.PreventPublicIndexing,
		PublishDateInTitle:    get.PublishDateInTitle,
		AvailableFrom:         get.AvailableFrom,
		AvailableTo:           get.AvailableTo,
		AssetID:               get.AssetID,
		Assets:                nraw(string(get.Assets)),
		PublishedAt:           null_v4.TimeFrom(get.PublishedAt),
		ProductionDate:        null_v4.TimeFrom(get.ProductionDate),
		Images:                nraw(images),
		OriginalTitle:         get.OriginalTitle,
		OriginalDescription:   get.OriginalDescription,
		Title:                 nraw(string(get.Title)),
		Description:           nraw(string(get.Description)),
		ExtraDescription:      get.ExtraDescription,
		TagIds:                get.TagIds,
		Duration:              get.Duration,
		AssetDateUpdated:      get.AssetDateUpdated,
		Agerating:             get.Agerating,
		Audience:              get.Audience,
		ContentType:           get.ContentType,
		CopyrightHolderID:     get.CopyrightHolderID,
		OverrideUrl:           get.OverrideUrl,
	}

	fromGet := q.mapToEpisodes([]getEpisodesRow{get})
	fromList := q.mapListToEpisodes([]listEpisodesRow{list})
	require.Len(t, fromGet, 1)
	require.Len(t, fromList, 1)
	assert.Equal(t, fromGet[0], fromList[0])
	assert.Equal(t, "https://example.com/override", fromList[0].OverrideURL.ValueOrZero())
}

// listEpisodes reads mediaitems_view_v2 and getEpisodes reads mediaitems_by_episodes_v2,
// so sqlc infers different nullability and the rows can't share a mapper; keep their columns in sync.
func TestListAndGetEpisodesSelectSameColumns(t *testing.T) {
	names := func(v any) []string {
		rt := reflect.TypeOf(v)
		var out []string
		for i := 0; i < rt.NumField(); i++ {
			out = append(out, rt.Field(i).Name)
		}
		return out
	}
	assert.Equal(t, names(getEpisodesRow{}), names(listEpisodesRow{}))
}
