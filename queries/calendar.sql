-- name: getCurrentCalendarEntry :one
SELECT e.id,
       e.start,
       e.end
FROM calendarentries e
WHERE e.status = 'published'
  AND e.start <= now()
  AND e.end > @ends_after::timestamptz
ORDER BY e.start DESC
LIMIT 1;

-- name: getCurrentMeetingEntry :one
SELECT e.id,
       e.start,
       e.end
FROM calendarentries e
WHERE e.status = 'published'
  AND e.link_type = 'episode'
  AND e.episode_id IS NOT NULL
  AND NOT COALESCE(e.is_replay, false)
  AND e.start <= now()
  AND e.end > now()
ORDER BY e.start DESC
LIMIT 1;

-- name: getCalendarEntries :many
SELECT e.id,
       e.event_id,
       e.link_type,
       e.start,
       e.end,
       COALESCE(e.is_replay, false) = true AS is_replay,
       ea.id                               AS episode_id,
       se.id                               AS season_id,
       sh.id                               AS show_id,
       ts.title,
       ts.description,
       e.buffer_available_hours,
       e.buffer_start,
       e.buffer_end,
       EXISTS (SELECT 1
               FROM episode_availability ea2
                        JOIN episodes e2 ON e2.id = ea2.id
                        JOIN mediaitems mi2 ON mi2.id = e2.mediaitem_id
               WHERE ea2.id = e.episode_id
                 AND ea2.published
                 AND mi2.asset_id IS NOT NULL) AS episode_published,
       EXISTS (SELECT 1
               FROM episode_availability ea3
                        JOIN episode_roles er3 ON er3.id = ea3.id
               WHERE ea3.id = e.episode_id
                 AND ea3.published
                 AND ea3.published_on > now()
                 AND NOT (er3.roles_earlyaccess && @roles::varchar[]))
                                           AS episode_locked,
       COALESCE((SELECT bool_or(cu.usergroups_code = ANY (@roles::varchar[]))
                 FROM calendarentries_usergroups_buffer cu
                 WHERE cu.calendarentries_id = e.id),
                true)::boolean             AS buffer_allowed
FROM calendarentries e
         LEFT JOIN LATERAL (SELECT json_object_agg(ts.languages_code, ts.title)       AS title,
                                   json_object_agg(ts.languages_code, ts.description) AS description
                            FROM calendarentries_translations ts
                            WHERE ts.calendarentries_id = e.id) ts ON true
         LEFT JOIN episode_roles er ON er.id = e.episode_id AND er.roles && @roles::varchar[]
         LEFT JOIN episode_availability ea ON ea.id = er.id AND ea.published
         LEFT JOIN seasons se ON se.id = e.season_id AND se.status = 'published'
         LEFT JOIN shows sh ON sh.id = e.show_id AND sh.status = 'published'
WHERE e.status = 'published'
  AND e.id = ANY (@ids::int[]);

-- name: getCalendarEntryIDsForEvents :many
SELECT e.id, e.event_id as parent_id
FROM calendarentries e
WHERE e.status = 'published'
  AND e.event_id = ANY (@ids::int[])
ORDER BY e.start;

-- name: getCalendarEntryIDsForPeriod :many
SELECT e.id
FROM calendarentries e
WHERE e.status = 'published'
  AND (e.start >= @from_date::timestamptz AND e.start <= @to_date::timestamptz)
ORDER BY e.start;

-- name: listEvents :many
WITH t AS (SELECT ts.events_id,
                  json_object_agg(ts.languages_code, ts.title) AS title
           FROM events_translations ts
           GROUP BY ts.events_id)
SELECT e.id,
       e.start,
       e.end,
       t.title
FROM events e
         LEFT JOIN t ON e.id = t.events_id
WHERE e.status = 'published'
  AND e.end >= now() - '1 year'::interval
ORDER BY e.start;

-- name: getEvents :many
WITH t AS (SELECT ts.events_id,
                  json_object_agg(ts.languages_code, ts.title) AS title
           FROM events_translations ts
           GROUP BY ts.events_id)
SELECT e.id,
       e.start,
       e.end,
       t.title
FROM events e
         LEFT JOIN t ON e.id = t.events_id
WHERE e.status = 'published'
  AND e.id = ANY ($1::int[]);

-- name: getEventIDsForPeriod :many
SELECT e.id
FROM events e
WHERE e.status = 'published'
  AND ((e.start >= @from_date::timestamptz AND e.start <= @to_date::timestamptz) OR
       (e.end >= @from_date::timestamptz AND e.end <= @to_date::timestamptz))
ORDER BY e.start;

-- name: getCalendarEntriesByID :many
SELECT e.id,
       e.event_id,
       e.link_type,
       e.start,
       e.end,
       COALESCE(e.is_replay, false) = true AS is_replay,
       ea.id                               AS episode_id,
       se.id                               AS season_id,
       sh.id                               AS show_id,
       ts.title,
       ts.description,
       e.buffer_available_hours,
       e.buffer_start,
       e.buffer_end,
       EXISTS (SELECT 1
               FROM episode_availability ea2
                        JOIN episodes e2 ON e2.id = ea2.id
                        JOIN mediaitems mi2 ON mi2.id = e2.mediaitem_id
               WHERE ea2.id = e.episode_id
                 AND ea2.published
                 AND mi2.asset_id IS NOT NULL) AS episode_published,
       EXISTS (SELECT 1
               FROM episode_availability ea3
               WHERE ea3.id = e.episode_id
                 AND ea3.published
                 AND ea3.published_on > now())
                                           AS episode_locked,
       true                                AS buffer_allowed
FROM calendarentries e
         LEFT JOIN LATERAL (SELECT json_object_agg(ts.languages_code, ts.title)       AS title,
                                   json_object_agg(ts.languages_code, ts.description) AS description
                            FROM calendarentries_translations ts
                            WHERE ts.calendarentries_id = e.id) ts ON true
         LEFT JOIN episode_roles er ON er.id = e.episode_id
         LEFT JOIN episode_availability ea ON ea.id = er.id
         LEFT JOIN seasons se ON se.id = e.season_id
         LEFT JOIN shows sh ON sh.id = e.show_id
WHERE e.id = ANY ($1::int[]);

-- name: GetCalendarEntriesTranslatable :many
SELECT e.id, COALESCE(et.title, '')::varchar AS title, description
FROM calendarentries_translations et
    JOIN calendarentries e ON e.id = et.calendarentries_id
WHERE et.languages_code ='no'
  AND et.date_updated > @date_updated
  AND e.status = ANY ('{published,unlisted}');

-- name: getCalendarEntryIDsForEpisodes :many
SELECT e.id, e.episode_id as parent_id
FROM calendarentries e
WHERE e.status = 'published'
  AND e.link_type = 'episode'
  AND e.episode_id = ANY (@ids::int[])
ORDER BY e.end DESC;
