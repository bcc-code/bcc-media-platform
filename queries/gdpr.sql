-- name: FindGdprUserIDs :many
SELECT u.id::varchar AS id
FROM users.users u
WHERE u.id = @query::varchar
   OR lower(u.email) = lower(@query::varchar)
UNION
SELECT p.user_id::varchar AS id
FROM users.profiles p
WHERE p.user_id = @query::varchar;

-- name: GdprDeleteCollectionEntries :execrows
DELETE FROM users.collectionentries
WHERE collection_id IN (SELECT c.id FROM users.collections c
                        JOIN users.profiles p ON p.id = c.profile_id
                        WHERE p.user_id = @user_id::varchar);

-- name: GdprDeleteCollections :execrows
DELETE FROM users.collections
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteDevices :execrows
DELETE FROM users.devices
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteTaskAnswers :execrows
DELETE FROM users.taskanswers
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteProgress :execrows
DELETE FROM users.progress
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteMediaProgress :execrows
DELETE FROM users.media_progress
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteAchievements :execrows
DELETE FROM users.achievements
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteSurveyQuestionAnswers :execrows
DELETE FROM users.surveyquestionanswers
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteSubscriptions :execrows
DELETE FROM users.subscriptions
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteExports :execrows
DELETE FROM users.exports
WHERE profile_id IN (SELECT id FROM users.profiles WHERE user_id = @user_id::varchar);

-- name: GdprDeleteProfiles :many
DELETE FROM users.profiles
WHERE user_id = @user_id::varchar
RETURNING applicationgroup_id;

-- name: GdprDeleteUser :execrows
DELETE FROM users.users
WHERE id = @user_id::varchar;

-- name: InsertBlockedUser :exec
INSERT INTO users.blocked_users (identity_hash, note, blocked_by)
VALUES (@identity_hash::text, sqlc.narg('note')::text, @blocked_by::text)
ON CONFLICT (identity_hash) DO NOTHING;

-- name: DeleteBlockedUser :execrows
DELETE FROM users.blocked_users
WHERE id = @id::uuid;

-- name: IsUserBlocked :one
SELECT EXISTS (SELECT 1 FROM users.blocked_users WHERE identity_hash = @identity_hash::text);

-- name: ListBlockedUserHashes :many
SELECT identity_hash
FROM users.blocked_users;

-- name: ListBlockedUsers :many
SELECT id, note, blocked_by, blocked_at, count(*) OVER () AS total
FROM users.blocked_users
ORDER BY blocked_at DESC
LIMIT @lim::int OFFSET @off::int;
