package graph

import (
	"context"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/cursors"
	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/bcc-code/bcc-media-platform/backend/items/collection"
	"github.com/bcc-code/bcc-media-platform/backend/uistrings"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/google/uuid"
	"github.com/samber/lo"
)

type itemPageKind string

const (
	itemPageShow     itemPageKind = "show"
	itemPagePlaylist itemPageKind = "playlist"
	itemPageEvent    itemPageKind = "event"
	itemPagePerson   itemPageKind = "person"
	// Collection pages: a single list section whose id is the page code.
	itemPageCollection itemPageKind = "c"
)

const (
	itemSectionDetails = "details"
	itemSectionActions = "actions"
	itemSectionItems   = "items"
)

// itemPageRef identifies a generated page: code "<kind>-<id>", sections "<code>:<part>".
type itemPageRef struct {
	kind itemPageKind
	id   string
}

func (p itemPageRef) code() string { return string(p.kind) + "-" + p.id }

func (p itemPageRef) sectionID(part string) string {
	if p.kind == itemPageCollection {
		return p.code()
	}
	return p.code() + ":" + part
}

// The id must parse for its kind, so CMS page codes like "show-highlights" are not taken over.
func parseItemPageCode(code string) (itemPageRef, bool) {
	kind, id, ok := strings.Cut(code, "-")
	if !ok {
		return itemPageRef{}, false
	}
	ref := itemPageRef{kind: itemPageKind(kind), id: id}
	switch ref.kind {
	case itemPageShow, itemPageEvent, itemPageCollection:
		_, err := strconv.Atoi(id)
		return ref, err == nil
	case itemPagePlaylist, itemPagePerson:
		_, err := uuid.Parse(id)
		return ref, err == nil
	}
	return itemPageRef{}, false
}

func parseItemSectionID(id string) (itemPageRef, string, bool) {
	code, part, ok := strings.Cut(id, ":")
	if !ok {
		ref, ok := parseItemPageCode(id)
		if ok && ref.kind == itemPageCollection {
			return ref, itemSectionItems, true
		}
		return itemPageRef{}, "", false
	}
	ref, ok := parseItemPageCode(code)
	if !ok {
		return itemPageRef{}, "", false
	}
	switch part {
	case itemSectionDetails, itemSectionActions, itemSectionItems:
		return ref, part, true
	}
	return itemPageRef{}, "", false
}

func (r *Resolver) itemPage(ctx context.Context, ref itemPageRef) (*model.Page, error) {
	page := &model.Page{ID: ref.code(), Code: ref.code()}
	switch ref.kind {
	case itemPageShow:
		s, err := r.QueryRoot().Show(ctx, ref.id)
		if err != nil || s == nil {
			return nil, err
		}
		page.Title, page.Description = s.Title, &s.Description
	case itemPagePlaylist:
		p, err := r.QueryRoot().Playlist(ctx, ref.id)
		if err != nil || p == nil {
			return nil, err
		}
		page.Title, page.Description = p.Title, p.Description
	case itemPageEvent:
		e, err := r.QueryRoot().Event(ctx, ref.id)
		if err != nil || e == nil {
			return nil, err
		}
		page.Title = e.Title
	case itemPagePerson:
		p, err := r.QueryRoot().Person(ctx, ref.id)
		if err != nil || p == nil {
			return nil, err
		}
		page.Title = p.Name
	case itemPageCollection:
		c, err := r.Loaders.CollectionLoader.Get(ctx, utils.AsInt(ref.id))
		if err != nil || c == nil {
			return nil, err
		}
		page.Title = c.Title.Get(user.LanguagesFrom(ctx))
	}
	return page, nil
}

func itemPageHeaderImageStyle(kind itemPageKind) *model.ImageStyle {
	styles := map[itemPageKind]model.ImageStyle{
		itemPageShow:     model.ImageStylePoster,
		itemPagePerson:   model.ImageStyleAvatar,
		itemPagePlaylist: model.ImageStyleSquareCover,
		itemPageEvent:    model.ImageStyleWideCover,
	}
	if s, ok := styles[kind]; ok {
		return &s
	}
	return nil
}

var cropAspectRatios = map[model.ImageStyle]string{
	model.ImageStyleAvatar:      "1:1",
	model.ImageStyleSquareCover: "1:1",
	model.ImageStyleWideCover:   "16:9",
}

// Crop styles are cut from the item's default image.
func (r *Resolver) itemPageImage(ctx context.Context, ref itemPageRef, style *model.ImageStyle) (*string, error) {
	var aspectRatio string
	if style != nil {
		if ar, ok := cropAspectRatios[*style]; ok {
			aspectRatio = ar
			style = nil
		}
	}
	img, err := r.itemPageSourceImage(ctx, ref, style)
	if err != nil || img == nil || *img == "" || aspectRatio == "" {
		return img, err
	}
	cropped := common.CropImageURL(*img, aspectRatio)
	return &cropped, nil
}

func (r *Resolver) itemPageSourceImage(ctx context.Context, ref itemPageRef, style *model.ImageStyle) (*string, error) {
	switch ref.kind {
	case itemPageShow:
		return r.Show().Image(ctx, &model.Show{ID: ref.id}, style)
	case itemPagePlaylist:
		return r.Playlist().Image(ctx, &model.Playlist{ID: ref.id}, style)
	case itemPagePerson:
		return r.Person().Image(ctx, &model.Person{ID: ref.id}, style)
	case itemPageEvent:
		e, err := r.QueryRoot().Event(ctx, ref.id)
		if err != nil || e == nil {
			return nil, err
		}
		return &e.Image, nil
	}
	return nil, nil
}

var eventTimeZone = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Oslo")
	if err != nil {
		panic(err)
	}
	return loc
}()

func (r *Resolver) itemPageDetails(ctx context.Context, ref itemPageRef) (*string, error) {
	l := uistrings.For(user.LanguagesFrom(ctx))
	var details string
	switch ref.kind {
	case itemPageShow:
		seasonIDs, err := r.GetFilteredLoaders(ctx).SeasonsLoader.Get(ctx, utils.AsInt(ref.id))
		if err != nil {
			return nil, err
		}
		episodeIDs, err := r.showEpisodeIDs(ctx, utils.AsInt(ref.id))
		if err != nil {
			return nil, err
		}
		var seasons string
		if len(seasonIDs) > 1 {
			seasons = l.Count(uistrings.Seasons, len(seasonIDs))
		}
		details = uistrings.Join(seasons, l.Count(uistrings.Episodes, len(episodeIDs)))
	case itemPagePlaylist:
		p, err := r.Loaders.PlaylistLoader.Get(ctx, utils.AsUuid(ref.id))
		if err != nil || p == nil || !p.CollectionID.Valid {
			return nil, err
		}
		entries, err := r.GetCollectionEntries(ctx, int(p.CollectionID.Int64), nil)
		if err != nil {
			return nil, err
		}
		duration, err := r.entriesDuration(ctx, entries)
		if err != nil {
			return nil, err
		}
		details = uistrings.Join(l.Count(uistrings.Items, len(entries)), l.Duration(duration))
	case itemPagePerson:
		episodeIDs, err := r.personEpisodeIDs(ctx, utils.AsUuid(ref.id))
		if err != nil {
			return nil, err
		}
		details = l.Count(uistrings.Items, len(episodeIDs))
	case itemPageEvent:
		e, err := r.Loaders.EventLoader.Get(ctx, utils.AsInt(ref.id))
		if err != nil || e == nil {
			return nil, err
		}
		details = l.DateRange(e.Start.In(eventTimeZone), e.End.In(eventTimeZone))
	default:
		return nil, nil
	}
	return &details, nil
}

// Total seconds of the episode entries; other entry types have no duration.
func (r *Resolver) entriesDuration(ctx context.Context, entries []collection.Entry) (int, error) {
	var ids []int
	for _, e := range entries {
		if e.Collection == common.CollectionEpisodes {
			ids = append(ids, utils.AsInt(e.ID))
		}
	}
	episodes, err := r.Loaders.EpisodeLoader.GetMany(ctx, ids)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, e := range episodes {
		if e != nil {
			total += e.Duration
		}
	}
	return total, nil
}

func itemPageSections(ref itemPageRef) []model.Section {
	if ref.kind == itemPageCollection {
		return []model.Section{&model.ListSection{ID: ref.sectionID(itemSectionItems)}}
	}
	var items model.Section = &model.ListSection{ID: ref.sectionID(itemSectionItems), Size: model.SectionSizeMedium}
	switch ref.kind {
	case itemPageEvent:
		items = &model.CalendarEntriesSection{ID: ref.sectionID(itemSectionItems)}
	case itemPageShow:
		items = &model.ShowListSection{ID: ref.sectionID(itemSectionItems)}
	}
	return []model.Section{
		&model.PageDetailsSection{ID: ref.sectionID(itemSectionDetails)},
		&model.ActionsSection{ID: ref.sectionID(itemSectionActions)},
		items,
	}
}

func itemPageSectionPagination(ref itemPageRef, first, offset *int, cursor *string) *model.SectionPagination {
	page := utils.Paginate(itemPageSections(ref), first, offset, nil, cursors.ParseOrDefaultOffsetCursor(cursor))
	return sectionPagination(&page, page.Items)
}

func itemPageSection(id string) (model.Section, bool) {
	ref, _, ok := parseItemSectionID(id)
	if !ok {
		return nil, false
	}
	return lo.Find(itemPageSections(ref), func(s model.Section) bool { return s.GetID() == id })
}

func (r *Resolver) itemPageListItems(ctx context.Context, ref itemPageRef, first, offset *int, cursor *string) (*model.SectionItemPagination, error) {
	var episodeIDs []int
	var err error
	switch ref.kind {
	case itemPageCollection:
		return getSectionItemsForCollectionPage(ctx, r, utils.AsInt(ref.id), first, offset, cursor)
	case itemPagePlaylist:
		p, err := r.Loaders.PlaylistLoader.Get(ctx, utils.AsUuid(ref.id))
		if err != nil {
			return nil, err
		}
		if p == nil || !p.CollectionID.Valid {
			return nil, merry.Errorf("no list items for playlist %s", ref.id)
		}
		return getSectionItemsForCollectionPage(ctx, r, int(p.CollectionID.Int64), first, offset, cursor)
	case itemPagePerson:
		episodeIDs, err = r.personEpisodeIDs(ctx, utils.AsUuid(ref.id))
	default:
		return nil, merry.Errorf("no list items for %s pages", ref.kind)
	}
	if err != nil {
		return nil, err
	}

	entries := lo.Map(episodeIDs, func(id int, i int) collection.Entry {
		return collection.Entry{ID: strconv.Itoa(id), Collection: common.CollectionEpisodes, Sort: i}
	})
	page := utils.Paginate(entries, first, offset, nil, cursors.ParseOrDefaultOffsetCursor(cursor))

	ls := r.GetLoaders()
	preloadEntryLoaders(ctx, ls, page.Items)
	items, err := mapCollectionEntriesToSectionItems(ctx, ls, page.Items, common.ImageStyleDefault, false)
	if err != nil {
		return nil, err
	}

	return sectionItemPagination(&page, items), nil
}

// Episodes of all seasons the caller can access, in season order.
func (r *Resolver) showEpisodeIDs(ctx context.Context, showID int) ([]int, error) {
	fl := r.GetFilteredLoaders(ctx)
	seasonIDs, err := fl.SeasonsLoader.Get(ctx, showID)
	if err != nil {
		return nil, err
	}
	perSeason, err := fl.EpisodesLoader.GetMany(ctx, common.MappingValues(seasonIDs))
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, episodes := range perSeason {
		ids = append(ids, common.MappingValues(episodes)...)
	}
	return ids, nil
}

// Chapter contributions count as their primary episode.
func (r *Resolver) personEpisodeIDs(ctx context.Context, personID uuid.UUID) ([]int, error) {
	contributions, err := r.GetPersonalizedLoaders(ctx).ContributionsForPersonLoader.Get(ctx, personID)
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, c := range contributions {
		switch c.ItemType {
		case "episode":
			ids = append(ids, utils.AsInt(c.ItemID))
		case "chapter":
			m, err := r.Loaders.MediaItemPrimaryEpisodeIDLoader.Get(ctx, c.MediaItemID)
			if err != nil {
				return nil, err
			}
			if m != nil {
				ids = append(ids, m.Value)
			}
		}
	}
	return lo.Uniq(ids), nil
}

// Seasons the caller can access, with their accessible episodes; empty seasons are left out.
func (r *Resolver) showListSectionGroups(ctx context.Context, sectionID string) ([]*model.SeasonGroup, error) {
	ref, _, ok := parseItemSectionID(sectionID)
	if !ok || ref.kind != itemPageShow {
		return nil, merry.Errorf("invalid show list section id: %s", sectionID)
	}
	fl := r.GetFilteredLoaders(ctx)
	seasonMappings, err := fl.SeasonsLoader.Get(ctx, utils.AsInt(ref.id))
	if err != nil {
		return nil, err
	}
	seasonIDs := common.MappingValues(seasonMappings)
	perSeason, err := fl.EpisodesLoader.GetMany(ctx, seasonIDs)
	if err != nil {
		return nil, err
	}
	var episodeIDs []int
	for _, episodes := range perSeason {
		episodeIDs = append(episodeIDs, common.MappingValues(episodes)...)
	}
	seasons, err := r.Loaders.SeasonLoader.GetMany(ctx, seasonIDs)
	if err != nil {
		return nil, err
	}
	episodes, err := r.Loaders.EpisodeLoader.GetMany(ctx, episodeIDs)
	if err != nil {
		return nil, err
	}
	seasonsByID := lo.KeyBy(seasons, func(s *common.Season) int { return s.ID })
	episodesByID := lo.KeyBy(episodes, func(e *common.Episode) int { return e.ID })

	groups := make([]*model.SeasonGroup, 0, len(seasonIDs))
	for i, seasonID := range seasonIDs {
		season, ok := seasonsByID[seasonID]
		if !ok {
			continue
		}
		group := &model.SeasonGroup{Season: model.SeasonFrom(ctx, season)}
		for _, id := range common.MappingValues(perSeason[i]) {
			if e, ok := episodesByID[id]; ok {
				group.Episodes = append(group.Episodes, model.EpisodeFrom(ctx, e))
			}
		}
		if len(group.Episodes) > 0 {
			groups = append(groups, group)
		}
	}
	return groups, nil
}

func (r *Resolver) calendarEntriesSectionGroups(ctx context.Context, sectionID string) ([]*model.CalendarEntryGroup, error) {
	ref, _, ok := parseItemSectionID(sectionID)
	if !ok || ref.kind != itemPageEvent {
		return nil, merry.Errorf("invalid calendar entries section id: %s", sectionID)
	}
	ids, err := r.GetLoaders().EventEntriesLoader.Get(ctx, utils.AsInt(ref.id))
	if err != nil {
		return nil, err
	}
	entries, err := r.GetFilteredLoaders(ctx).CalendarEntryLoader.GetMany(ctx, common.MappingValues(ids))
	if err != nil {
		return nil, err
	}

	groups := make([]*model.CalendarEntryGroup, 0, len(entries))
	for _, e := range entries {
		episodeIDs, err := r.calendarEntryEpisodeIDs(ctx, e)
		if err != nil {
			return nil, err
		}
		episodes, err := r.Loaders.EpisodeLoader.GetMany(ctx, episodeIDs)
		if err != nil {
			return nil, err
		}
		groups = append(groups, &model.CalendarEntryGroup{
			Entry:    model.CalendarEntryFrom(ctx, e),
			Episodes: utils.MapWithCtx(ctx, episodes, model.EpisodeFrom),
		})
	}
	return groups, nil
}

func (r *Resolver) calendarEntryEpisodeIDs(ctx context.Context, e *common.CalendarEntry) ([]int, error) {
	if !e.ItemID.Valid {
		return nil, nil
	}
	itemID := int(e.ItemID.Int64)
	switch e.Type.String {
	case "episode":
		allowed, err := r.GetFilteredLoaders(ctx).EpisodeFilterLoader.Get(ctx, itemID)
		if err != nil || allowed == nil {
			return nil, err
		}
		return []int{*allowed}, nil
	case "season":
		episodes, err := r.GetFilteredLoaders(ctx).EpisodesLoader.Get(ctx, itemID)
		return common.MappingValues(episodes), err
	case "show":
		return r.showEpisodeIDs(ctx, itemID)
	}
	return nil, nil
}
