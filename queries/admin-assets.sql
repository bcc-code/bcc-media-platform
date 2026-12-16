-- Read-only asset queries for the admin API (graph/admin, `assets` resource).

-- name: AdminGetAssets :many
SELECT id, name, mediabanken_id, duration, source, primary_media_type,
       main_storage_path, encoding_version, status
FROM assets
WHERE id = ANY (@ids::int[])
ORDER BY id;

-- name: AdminGetAssetByStoragePath :one
SELECT id, name, mediabanken_id, duration, source, primary_media_type,
       main_storage_path, encoding_version, status
FROM assets
WHERE main_storage_path = @path::text
  AND (sqlc.narg(encoding_version)::text IS NULL OR encoding_version = sqlc.narg(encoding_version)::text)
ORDER BY id DESC
LIMIT 1;

-- name: AdminListAssets :many
SELECT a.id, a.name, a.mediabanken_id, a.duration, a.source, a.primary_media_type,
       a.main_storage_path, a.encoding_version, a.status
FROM assets a
WHERE a.id > @after_id::int
  AND (cardinality(@encoding_versions::text[]) = 0 OR a.encoding_version = ANY (@encoding_versions::text[]))
  AND (sqlc.narg(min_duration)::int IS NULL OR a.duration >= sqlc.narg(min_duration)::int)
  AND (sqlc.narg(max_duration)::int IS NULL OR a.duration <= sqlc.narg(max_duration)::int)
  AND (sqlc.narg(linked)::bool IS NULL OR sqlc.narg(linked)::bool = (
        EXISTS (SELECT 1 FROM episodes e WHERE e.asset_id = a.id)
        OR EXISTS (SELECT 1 FROM episodes_assets ea WHERE ea.assets_id = a.id)
        OR EXISTS (SELECT 1 FROM mediaitems m WHERE m.asset_id = a.id)
        OR EXISTS (SELECT 1 FROM mediaitems_assets ma WHERE ma.assets_id = a.id)))
  AND (NOT @exclude_migrated::bool OR a.main_storage_path IS NULL OR NOT EXISTS (
        SELECT 1 FROM assets n
        WHERE n.main_storage_path = a.main_storage_path
          AND n.encoding_version = 'bccm-b2-v1'
          AND n.id <> a.id))
ORDER BY a.id
LIMIT @limit_count::int;

-- name: AdminGetAssetFiles :many
SELECT asset_id, path, storage, mime_type, type,
       audio_language_id, subtitle_language_id, resolution, size
FROM assetfiles
WHERE asset_id = ANY (@asset_ids::int[])
ORDER BY asset_id, id;

-- name: AdminGetAssetAudioLanguages :many
SELECT DISTINCT s.asset_id, l.languages_code::text AS code
FROM assetstreams s
         JOIN assetstreams_audio_languages l ON l.assetstreams_id = s.id
WHERE s.asset_id = ANY (@asset_ids::int[])
ORDER BY s.asset_id, code;

-- name: AdminGetAssetSubtitleLanguages :many
SELECT DISTINCT s.asset_id, l.languages_code::text AS code
FROM assetstreams s
         JOIN assetstreams_subtitle_languages l ON l.assetstreams_id = s.id
WHERE s.asset_id = ANY (@asset_ids::int[])
ORDER BY s.asset_id, code;

-- name: AdminGetLinkedAssetIDs :many
SELECT a.id
FROM assets a
WHERE a.id = ANY (@ids::int[])
  AND (EXISTS (SELECT 1 FROM episodes e WHERE e.asset_id = a.id)
    OR EXISTS (SELECT 1 FROM episodes_assets ea WHERE ea.assets_id = a.id)
    OR EXISTS (SELECT 1 FROM mediaitems m WHERE m.asset_id = a.id)
    OR EXISTS (SELECT 1 FROM mediaitems_assets ma WHERE ma.assets_id = a.id));
