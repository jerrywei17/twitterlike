-- name: CreateProfileIfAbsent :execrows
INSERT INTO profiles (user_id, handle, display_name, avatar_url, created_at, updated_at)
VALUES (@user_id, @handle, @display_name, @avatar_url, @created_at, @created_at)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetProfile :one
SELECT * FROM profiles WHERE user_id = $1;

-- name: GetProfileByHandle :one
SELECT * FROM profiles WHERE lower(handle) = lower(@handle);

-- name: GetProfiles :many
SELECT * FROM profiles WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: HandleOwner :one
SELECT user_id FROM profiles WHERE lower(handle) = lower(@handle);

-- name: UpdateProfile :one
UPDATE profiles
SET display_name = COALESCE(sqlc.narg('display_name'), display_name),
    bio          = COALESCE(sqlc.narg('bio'), bio),
    updated_at   = @updated_at
WHERE user_id = @user_id
RETURNING *;

-- name: ChangeHandle :one
UPDATE profiles
SET handle = @handle, updated_at = @updated_at
WHERE user_id = @user_id
RETURNING *;

-- name: DeleteProfile :exec
DELETE FROM profiles WHERE user_id = $1;

-- 使用 profiles_handle_lower_idx。
-- name: GetProfilesByHandles :many
SELECT * FROM profiles WHERE lower(handle) = ANY(@handles::TEXT[]);

-- name: SetAvatar :one
UPDATE profiles
SET avatar_url = @avatar_url, updated_at = @updated_at
WHERE user_id = @user_id
RETURNING *;
