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
    location     = COALESCE(sqlc.narg('location'), location),
    website      = COALESCE(sqlc.narg('website'), website),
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

-- 搜尋：@pattern 為已跳脫的 '%term%'（小寫），@term 為小寫的原詞。依相符程度排序後以 offset 分頁。
-- name: SearchProfiles :many
SELECT * FROM profiles
WHERE (lower(handle) LIKE @pattern OR lower(display_name) LIKE @pattern) AND NOT suspended
ORDER BY
    CASE
        WHEN lower(handle) = @term::TEXT THEN 0
        WHEN starts_with(lower(handle), @term::TEXT) THEN 1
        WHEN starts_with(lower(display_name), @term::TEXT) THEN 2
        ELSE 3
    END,
    lower(handle)
LIMIT @max_rows OFFSET @skip;

-- name: SetProtected :execrows
UPDATE profiles SET protected = @protected WHERE user_id = @user_id;

-- name: SetSuspended :execrows
UPDATE profiles SET suspended = @suspended WHERE user_id = @user_id;

-- name: SetBanner :one
UPDATE profiles
SET banner_url = @banner_url, updated_at = @updated_at
WHERE user_id = @user_id
RETURNING *;
