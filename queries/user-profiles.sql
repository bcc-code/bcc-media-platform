-- name: getProfiles :many
SELECT p.id,
       p.user_id,
       p.name,
       p.applicationgroup_id AS application_group_id
FROM users.profiles p
WHERE applicationgroup_id = @applicationgroup_id::uuid
  AND user_id = ANY (@user_id::varchar[]);

-- name: saveProfile :exec
INSERT INTO users.profiles (id, user_id, name, applicationgroup_id)
SELECT @id::uuid, @user_id::varchar, @name::varchar, @applicationgroup_id::uuid
WHERE NOT EXISTS (SELECT 1 FROM users.blocked_users b
                  WHERE b.identity_hash = encode(sha256(convert_to(@user_id::varchar, 'UTF8')), 'hex'))
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name;
