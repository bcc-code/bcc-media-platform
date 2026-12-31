-- name: getFilesForEpisodes :many
SELECT e.id AS episodes_id, NULL::varchar AS video_language, f.*
FROM episodes e
         JOIN mediaitems mi ON mi.id = e.mediaitem_id
         JOIN assetfiles f ON f.asset_id = mi.asset_id
WHERE e.id = ANY ($1::int[])
UNION ALL
SELECT e.id AS episodes_id, ma.language AS video_language, f.*
FROM episodes e
         JOIN mediaitems_assets ma ON ma.mediaitems_id = e.mediaitem_id
         JOIN assetfiles f ON f.asset_id = ma.assets_id
WHERE e.id = ANY ($1::int[])
ORDER BY episodes_id, video_language NULLS FIRST, id;

-- name: getFilesForAssets :many
SELECT 0::int as episodes_id, NULL::varchar AS video_language, f.*
FROM assets a
         JOIN assetfiles f ON a.id = f.asset_id
WHERE a.id = ANY ($1::int[]);

-- name: getStreamsForEpisodes :many
SELECT
    e.id AS episodes_id,
    s.asset_id,
    s.date_created,
    s.date_updated,
    s.encryption_key_id,
    s.extra_metadata,
    s.id,
    s.legacy_videourl_id,
    s.path,
    s.service,
    s.status,
    s.type,
    s.url,
    s.user_created,
    s.user_updated,
    s.configuration_id,
    a.primary_media_type,
    a.encoding_version,
    COALESCE(
                    array_agg(DISTINCT al.languages_code ORDER BY al.languages_code)
                    FILTER (WHERE al.languages_code IS NOT NULL),
                    '{}'
    )::text[] as audio_languages,
    COALESCE(
                    array_agg(DISTINCT sl.languages_code ORDER BY sl.languages_code)
                    FILTER (WHERE sl.languages_code IS NOT NULL),
                    '{}'
    )::text[] as subtitle_languages
FROM episodes e
         JOIN mediaitems mi ON mi.id = e.mediaitem_id
         JOIN assets a ON mi.asset_id = a.id
         JOIN assetstreams s ON a.id = s.asset_id
         LEFT JOIN assetstreams_audio_languages al ON al.assetstreams_id = s.id
         LEFT JOIN assetstreams_subtitle_languages sl ON sl.assetstreams_id = s.id
WHERE e.id = ANY ($1::int[])
GROUP BY e.id, s.id, s.asset_id, s.date_created, s.date_updated, s.encryption_key_id,
         s.extra_metadata::text, s.legacy_videourl_id, s.path, s.service, s.status,
         s.type, s.url, s.user_created, s.user_updated, s.configuration_id, a.primary_media_type, a.encoding_version;

-- name: getStreamsForAssets :many
SELECT
    0::int as episodes_id,
    s.asset_id,
    s.date_created,
    s.date_updated,
    s.encryption_key_id,
    s.extra_metadata,
    s.id,
    s.legacy_videourl_id,
    s.path,
    s.service,
    s.status,
    s.type,
    s.url,
    s.user_created,
    s.user_updated,
    s.configuration_id,
    a.primary_media_type,
    a.encoding_version,
    COALESCE(
                    array_agg(DISTINCT al.languages_code ORDER BY al.languages_code)
                    FILTER (WHERE al.languages_code IS NOT NULL),
                    '{}'
    )::text[] as audio_languages,
    COALESCE(
                    array_agg(DISTINCT sl.languages_code ORDER BY sl.languages_code)
                    FILTER (WHERE sl.languages_code IS NOT NULL),
                    '{}'
    )::text[] as subtitle_languages
FROM assets a
         JOIN assetstreams s ON a.id = s.asset_id
         LEFT JOIN assetstreams_audio_languages al ON al.assetstreams_id = s.id
         LEFT JOIN assetstreams_subtitle_languages sl ON sl.assetstreams_id = s.id
WHERE a.id = ANY ($1::int[])
GROUP BY s.id, s.asset_id, s.date_created, s.date_updated, s.encryption_key_id,
         s.extra_metadata::text, s.legacy_videourl_id, s.path, s.service, s.status,
         s.type, s.url, s.user_created, s.user_updated, s.configuration_id, a.primary_media_type, a.encoding_version;

-- name: ListUnusedAssets :many
SELECT a.id,
       a.main_storage_path,
       a.aws_arn,
       a.encoding_version
FROM assets a
WHERE a.date_created < @created_before::timestamptz
  AND a.encoding_version IS DISTINCT FROM 'azure_media_services'
  AND NOT EXISTS (SELECT 1 FROM episodes e WHERE e.asset_id = a.id)
  AND NOT EXISTS (SELECT 1 FROM episodes_assets ea WHERE ea.assets_id = a.id)
  AND NOT EXISTS (SELECT 1 FROM mediaitems m WHERE m.asset_id = a.id)
  AND NOT EXISTS (SELECT 1 FROM mediaitems_assets ma WHERE ma.assets_id = a.id)
ORDER BY a.date_created
LIMIT @max_count::int;

-- name: ListExpiredEpisodeFiles :many
-- Download files whose asset is only used by episodes that no longer need them.
WITH links AS (SELECT mi.id AS mediaitem_id, mi.asset_id
               FROM mediaitems mi
               WHERE mi.asset_id IS NOT NULL
               UNION
               SELECT ma.mediaitems_id, ma.assets_id
               FROM mediaitems_assets ma
               WHERE ma.assets_id IS NOT NULL),
     episode_assets AS (SELECT l.asset_id,
                               a.date_created AS asset_created,
                               e.status = 'unlisted' OR (e.status = 'published' AND
                                                         (e.season_id IS NULL OR
                                                          (se.status = 'published' AND s.status = 'published'))) AS live,
                               GREATEST(mi.published_at, se.publish_date, s.publish_date,
                                        mi.available_from, se.available_from, s.available_from) AS live_since,
                               EXISTS (SELECT 1
                                       FROM mediaitems_usergroups_download d
                                       WHERE d.mediaitems_id = mi.id
                                         AND d.usergroups_code = ANY (@keep_groups::varchar[])) AS keep_group
                        FROM episodes e
                                 JOIN mediaitems mi ON mi.id = e.mediaitem_id
                                 JOIN links l ON l.mediaitem_id = mi.id
                                 JOIN assets a ON a.id = l.asset_id
                                 LEFT JOIN seasons se ON se.id = e.season_id
                                 LEFT JOIN shows s ON s.id = se.show_id),
     expired AS (SELECT ea.asset_id
                 FROM episode_assets ea
                 GROUP BY ea.asset_id
                 HAVING bool_and(CASE
                                     WHEN ea.live AND ea.keep_group THEN false
                                     WHEN ea.live AND ea.live_since IS NOT NULL
                                         THEN ea.live_since < @cutoff::timestamptz
                                     ELSE ea.asset_created < @cutoff::timestamptz END)
                 EXCEPT
                 SELECT l.asset_id
                 FROM shorts sh
                          JOIN links l ON l.mediaitem_id = sh.mediaitem_id)
SELECT f.id, f.asset_id, f.path, f.storage, f.size
FROM assetfiles f
         JOIN expired x ON x.asset_id = f.asset_id
WHERE f.storage = ANY (@storages::varchar[])
  -- Everything outside mux/ may be a stream source.
  AND f.path LIKE '%/mux/%'
  AND NOT EXISTS (SELECT 1
                  FROM assetfiles o
                  WHERE ltrim(o.path, '/') = ltrim(f.path, '/')
                    AND o.storage = f.storage
                    AND o.asset_id NOT IN (SELECT asset_id FROM expired))
ORDER BY f.asset_id, f.id
LIMIT sqlc.narg(max_count)::int;

-- name: DeleteAssetFiles :exec
DELETE
FROM assetfiles
WHERE id = ANY (@ids::int[]);

-- name: DeleteAssetByID :exec
DELETE
FROM assets
WHERE id = @id;

-- name: AssetIDByARN :one
SELECT id
FROM assets
WHERE aws_arn = @aws_arn::varchar
LIMIT 1;

-- name: AssetIDsByMediabankenIDAndMinimumDuration :many
SELECT id
FROM assets
WHERE mediabanken_id = @mediabanken_id::varchar AND duration > @minimum_duration::int
ORDER BY date_created DESC;

-- name: InsertAsset :one
INSERT INTO assets (duration, encoding_version, legacy_id, main_storage_path,
                    mediabanken_id, name, status, aws_arn, source, primary_media_type, date_updated, date_created)
VALUES (@duration, @encoding_version, @legacy_id, @main_storage_path, @mediabanken_id, @name, @status, @aws_arn,
        @source, @primary_media_type, NOW(),
        NOW())
RETURNING id;

-- name: UpdateAssetStatus :exec
UPDATE assets
SET status = @status::varchar
WHERE id = @id;

-- name: UpdateAssetArn :exec
UPDATE assets
SET aws_arn = @aws_arn
WHERE id = @id;

-- name: InsertAssetFile :one
INSERT INTO assetfiles (asset_id, audio_language_id, subtitle_language_id, size, path, resolution, mime_type, type,
                        storage, date_updated, date_created)
VALUES (@asset_id, @audio_language_id, @subtitle_language_id, @size, @path, @resolution, @mime_type, @type, @storage,
        NOW(), NOW())
RETURNING id;

-- name: InsertAssetStream :one
INSERT INTO assetstreams (asset_id, encryption_key_id, extra_metadata, legacy_videourl_id, path, service, status, type,
                          url, configuration_id, date_updated, date_created)
VALUES (@asset_id, @encryption_key_id, @extra_metadata, @legacy_videourl_id, @path, @service, @status, @type, @url,
        @configuration_id, NOW(), NOW())
RETURNING id;

-- name: InsertAssetStreamAudioLanguage :one
INSERT INTO assetstreams_audio_languages (assetstreams_id, languages_code)
VALUES (@assetstreams_id, @languages_code)
RETURNING id;

-- name: InsertAssetStreamSubtitleLanguage :one
INSERT INTO assetstreams_subtitle_languages (assetstreams_id, languages_code)
VALUES (@assetstreams_id, @languages_code)
RETURNING id;

-- name: GetAssetStoragePath :one
SELECT main_storage_path
FROM assets
WHERE id = @id
LIMIT 1;

-- name: AssetByStoragePathAndEncoding :one
SELECT id, name, duration, mediabanken_id, source, primary_media_type, status
FROM assets
WHERE main_storage_path = @main_storage_path::varchar
  AND encoding_version = @encoding_version::varchar
ORDER BY id
LIMIT 1;

-- name: UpdateAssetMetadata :exec
UPDATE assets
SET name               = @name,
    duration           = @duration,
    mediabanken_id     = @mediabanken_id,
    source             = @source,
    primary_media_type = @primary_media_type,
    status             = @status,
    date_updated       = NOW()
WHERE id = @id;

-- name: UpdateAssetStream :exec
UPDATE assetstreams
SET type             = @type,
    configuration_id = @configuration_id,
    date_updated     = NOW()
WHERE id = @id;

-- name: DeleteAssetStreamAudioLanguages :exec
DELETE
FROM assetstreams_audio_languages
WHERE assetstreams_id = @assetstreams_id;

-- name: DeleteAssetStreamSubtitleLanguages :exec
DELETE
FROM assetstreams_subtitle_languages
WHERE assetstreams_id = @assetstreams_id;

-- name: DeleteAssetStream :exec
DELETE
FROM assetstreams
WHERE id = @id;

-- name: UpdateAssetFile :exec
UPDATE assetfiles
SET audio_language_id    = @audio_language_id,
    subtitle_language_id = @subtitle_language_id,
    size                 = @size,
    resolution           = @resolution,
    mime_type            = @mime_type,
    type                 = @type,
    storage              = @storage,
    date_updated         = NOW()
WHERE id = @id;

-- name: DeleteAssetFile :exec
DELETE
FROM assetfiles
WHERE id = @id;

-- name: LockAssetStoragePath :exec
SELECT pg_advisory_xact_lock(hashtext(@main_storage_path::text));

-- name: ListAssetRelinks :many
-- Linked assets (from_encoding) with a published asset in the same storage folder
-- (to_encoding), and what the target lacks compared to them.
-- Subtitles without a language code (AI generated, Estonian) are left out: the
-- old import stores them as an empty code, the B2 import does not store them at all.
-- Files with size -1 never arrived in S3, so the target need not have them.
WITH t AS (SELECT trim(BOTH '/' FROM main_storage_path) AS storage_path,
                  count(*)::int                         AS targets
           FROM assets
           WHERE encoding_version = @to_encoding::text
             AND status = 'published'
           GROUP BY 1)
SELECT o.id                                                             AS from_id,
       n.id                                                             AS to_id,
       trim(BOTH '/' FROM n.main_storage_path)::text                    AS storage_path,
       n.name,
       o.duration                                                       AS from_duration,
       n.duration                                                       AS to_duration,
       t.targets,
       (SELECT count(*) FROM assetstreams s WHERE s.asset_id = n.id)::int AS to_streams,
       (SELECT count(*) FROM assetfiles f WHERE f.asset_id = o.id AND f.size <> -1)::int AS from_files,
       (SELECT count(*) FROM assetfiles f WHERE f.asset_id = n.id)::int AS to_files,
       ARRAY(SELECT l.languages_code::text
             FROM assetstreams s
                      JOIN assetstreams_audio_languages l ON l.assetstreams_id = s.id
             WHERE s.asset_id = o.id AND l.languages_code IS NOT NULL
             EXCEPT
             SELECT l.languages_code::text
             FROM assetstreams s
                      JOIN assetstreams_audio_languages l ON l.assetstreams_id = s.id
             WHERE s.asset_id = n.id
             ORDER BY 1)::text[]                                        AS missing_audio,
       ARRAY(SELECT l.languages_code::text
             FROM assetstreams s
                      JOIN assetstreams_subtitle_languages l ON l.assetstreams_id = s.id
             WHERE s.asset_id = o.id AND l.languages_code <> ''
             EXCEPT
             SELECT l.languages_code::text
             FROM assetstreams s
                      JOIN assetstreams_subtitle_languages l ON l.assetstreams_id = s.id
             WHERE s.asset_id = n.id
             ORDER BY 1)::text[]                                        AS missing_subtitles
FROM assets o
         JOIN assets n ON trim(BOTH '/' FROM n.main_storage_path) = trim(BOTH '/' FROM o.main_storage_path)
         JOIN t ON t.storage_path = trim(BOTH '/' FROM n.main_storage_path)
WHERE o.encoding_version = @from_encoding::text
  AND n.encoding_version = @to_encoding::text
  AND n.status = 'published'
  AND trim(BOTH '/' FROM o.main_storage_path) <> ''
  AND (sqlc.narg(min_duration)::int IS NULL OR o.duration >= sqlc.narg(min_duration)::int)
  AND (sqlc.narg(max_duration)::int IS NULL OR o.duration <= sqlc.narg(max_duration)::int)
  AND (cardinality(@asset_ids::int[]) = 0 OR o.id = ANY (@asset_ids::int[]) OR n.id = ANY (@asset_ids::int[]))
  AND (EXISTS (SELECT 1 FROM episodes e WHERE e.asset_id = o.id)
    OR EXISTS (SELECT 1 FROM episodes_assets ea WHERE ea.assets_id = o.id)
    OR EXISTS (SELECT 1 FROM mediaitems m WHERE m.asset_id = o.id)
    OR EXISTS (SELECT 1 FROM mediaitems_assets ma WHERE ma.assets_id = o.id))
ORDER BY o.id;

-- name: RelinkEpisodes :execrows
UPDATE episodes SET asset_id = @to_id::int WHERE asset_id = @from_id::int;

-- name: RelinkEpisodesAssets :execrows
UPDATE episodes_assets SET assets_id = @to_id::int WHERE assets_id = @from_id::int;

-- name: RelinkMediaItems :execrows
UPDATE mediaitems SET asset_id = @to_id::int WHERE asset_id = @from_id::int;

-- name: RelinkMediaItemsAssets :execrows
UPDATE mediaitems_assets SET assets_id = @to_id::int WHERE assets_id = @from_id::int;

-- name: MoveAssetTimedMetadata :execrows
-- Moves an asset's chapters, unless the target has its own.
UPDATE timedmetadata
SET asset_id = @to_id::int
WHERE asset_id = @from_id::int
  AND NOT EXISTS (SELECT 1 FROM timedmetadata t WHERE t.asset_id = @to_id::int);
