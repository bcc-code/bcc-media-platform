package graph

import (
	"context"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/bcc-code/bcc-media-platform/backend/liveapp"
	"github.com/bcc-code/bcc-media-platform/backend/loaders"
	"github.com/bcc-code/bcc-media-platform/backend/memorycache"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/bcc-code/bcc-media-platform/backend/utils/testutils"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestEpisodeOverrideURL(t *testing.T) {
	db := testutils.NewDB(t)
	ctx := context.Background()
	q := sqlc.New(db)
	require.NoError(t, testutils.InsertDefaults(ctx, q))

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO globalconfig (live_online, livestream_url, date_updated, user_updated) VALUES (true, 'https://example.com/live.m3u8', now(), $1)`, testutils.DefaultUser)

	var episodeID, entryID int
	require.NoError(t, db.QueryRowContext(ctx, `
		WITH mi AS (INSERT INTO mediaitems (id, label, type) VALUES (gen_random_uuid(), 'Meeting', 'video') RETURNING id),
		     tr AS (INSERT INTO mediaitems_translations (mediaitems_id, languages_code, title) SELECT id, 'no', 'Møte' FROM mi)
		INSERT INTO episodes (status, uuid, mediaitem_id) SELECT 'draft', gen_random_uuid(), mi.id FROM mi
		RETURNING id`).Scan(&episodeID))
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO calendarentries (status, link_type, episode_id, start, "end")
		VALUES ('published', 'episode', $1, (now() AT TIME ZONE 'UTC') - interval '30 minutes', (now() AT TIME ZONE 'UTC') + interval '1 hour')
		RETURNING id`, episodeID).Scan(&entryID))
	exec(`INSERT INTO calendarentries_translations (calendarentries_id, languages_code, title) VALUES ($1, 'no', 'Møte')`, entryID)

	live := liveapp.Config{BaseURL: "https://live.bcc-connect.org"}
	resolverFor := func(name string) (*Resolver, context.Context) {
		t.Helper()
		memorycache.Delete(timestampCacheKey("global_config"))
		roles := []string{"bcc-members", t.Name() + "/" + name}
		r := &Resolver{
			Queries: q,
			Loaders: loaders.InitBatchLoaders(q, nil),
			LiveApp: live,
			FilteredLoaders: func(ctx context.Context) *loaders.LoadersWithPermissions {
				return loaders.GetLoadersForRoles(q, roles)
			},
		}
		gc := &gin.Context{Request: httptest.NewRequest("POST", "/query", nil)}
		gc.Set(user.CtxUser, &common.User{ActiveBCC: true})
		gc.Set(user.CtxRoles, roles)
		return r, utils.ContextWithGinContext(ctx, gc)
	}
	ep := &model.Episode{ID: strconv.Itoa(episodeID)}
	overrideURL := func(name string) *string {
		t.Helper()
		r, ctx := resolverFor(name)
		u, err := r.Episode().OverrideURL(ctx, ep)
		require.NoError(t, err)
		return u
	}
	locked := func(name string) bool {
		t.Helper()
		r, ctx := resolverFor(name)
		l, err := r.Episode().Locked(ctx, ep)
		require.NoError(t, err)
		return l
	}
	duration := func(name string) int {
		t.Helper()
		r, ctx := resolverFor(name)
		d, err := r.Episode().Duration(ctx, ep)
		require.NoError(t, err)
		return d
	}
	mediaAccess := func(name string) error {
		t.Helper()
		r, ctx := resolverFor(name)
		return r.validateEpisodeMediaAccess(ctx, episodeID)
	}

	require.Equal(t, lo.ToPtr(live.RootURL()), overrideURL("on air"))

	exec(`UPDATE calendarentries SET start = start - interval '3 hours', "end" = "end" - interval '3 hours' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr(live.ReplayURL(entryID)), overrideURL("in buffer after end"))

	exec(`UPDATE calendarentries SET buffer_available_hours = 1 WHERE id = $1`, entryID)
	require.Nil(t, overrideURL("buffer expired"))

	exec(`UPDATE calendarentries SET buffer_available_hours = NULL, start = start + interval '1 day', "end" = "end" + interval '1 day' WHERE id = $1`, entryID)
	require.Nil(t, overrideURL("upcoming"))

	exec(`UPDATE episodes SET override_url = 'https://example.com/manual' WHERE id = $1`, episodeID)
	require.Equal(t, lo.ToPtr("https://example.com/manual"), overrideURL("manual override"))

	exec(`UPDATE calendarentries SET start = start - interval '1 day', "end" = "end" - interval '1 day' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr("https://example.com/manual"), overrideURL("manual override during meeting"))
	exec(`UPDATE episodes SET override_url = NULL WHERE id = $1`, episodeID)
	require.Equal(t, lo.ToPtr(live.ReplayURL(entryID)), overrideURL("buffer again without manual override"))

	// The switch to the replay follows the buffer playback window's end, like the Live app.
	exec(`UPDATE calendarentries SET start = (now() AT TIME ZONE 'UTC') - interval '1 hour', "end" = (now() AT TIME ZONE 'UTC') - interval '2 minutes' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr(live.RootURL()), overrideURL("within lead-out after end"))

	exec(`UPDATE calendarentries SET "end" = (now() AT TIME ZONE 'UTC') - interval '6 minutes' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr(live.ReplayURL(entryID)), overrideURL("after lead-out"))

	exec(`UPDATE calendarentries SET buffer_end = (now() AT TIME ZONE 'UTC') + interval '10 minutes' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr(live.RootURL()), overrideURL("before buffer_end"))

	exec(`UPDATE calendarentries SET buffer_end = (now() AT TIME ZONE 'UTC') - interval '1 minute' WHERE id = $1`, entryID)
	require.Equal(t, lo.ToPtr(live.ReplayURL(entryID)), overrideURL("after buffer_end"))

	// A published episode without an asset has nothing to play, so the buffer stays.
	exec(`UPDATE episodes SET status = 'published' WHERE id = $1`, episodeID)
	exec(`UPDATE mediaitems SET published_at = now() - interval '1 hour' WHERE id = (SELECT mediaitem_id FROM episodes WHERE id = $1)`, episodeID)
	exec(`REFRESH MATERIALIZED VIEW episode_availability`)
	require.Equal(t, lo.ToPtr(live.ReplayURL(entryID)), overrideURL("published without asset"))
	exec(`UPDATE calendarentries SET buffer_start = start, buffer_end = start + interval '45 minutes' WHERE id = $1`, entryID)
	require.Equal(t, 45*60, duration("buffer duration"))

	exec(`WITH a AS (INSERT INTO assets (name, duration, status) VALUES ('Meeting', 60, 'published') RETURNING id)
		UPDATE mediaitems SET asset_id = (SELECT id FROM a) WHERE id = (SELECT mediaitem_id FROM episodes WHERE id = $1)`, episodeID)
	require.Nil(t, overrideURL("published with asset"))
	require.Equal(t, 0, duration("asset duration"))

	// An active buffer overrides a future publish date.
	exec(`INSERT INTO usergroups (code, name, date_created, date_updated, explicitly_available) VALUES ('bcc-members', 'Members', now(), now(), false) ON CONFLICT DO NOTHING`)
	exec(`INSERT INTO mediaitems_usergroups (mediaitems_id, usergroups_code) SELECT mediaitem_id, 'bcc-members' FROM episodes WHERE id = $1`, episodeID)
	exec(`UPDATE mediaitems SET published_at = now() + interval '1 day' WHERE id = (SELECT mediaitem_id FROM episodes WHERE id = $1)`, episodeID)
	exec(`REFRESH MATERIALIZED VIEW episode_availability`)
	require.Nil(t, overrideURL("future publish with asset"))
	require.False(t, locked("future publish in buffer"))
	require.NoError(t, mediaAccess("future publish in buffer"))

	exec(`UPDATE calendarentries SET buffer_available_hours = 0 WHERE id = $1`, entryID)
	require.True(t, locked("future publish without buffer"))
	require.ErrorIs(t, mediaAccess("future publish without buffer"), user.ErrPublishDateInFuture)
}
