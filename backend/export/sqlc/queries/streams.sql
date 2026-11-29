-- name: InsertStream :exec
-- TODO: streams shared by several episodes are only kept for the first one; a (id, episode_id) PK would export them for all.
INSERT OR IGNORE INTO streams (id, episode_id, url, audio_languages, subtitle_languages, type, video_language) VALUES (?,?,?,?,?,?,?);
