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

-- 鎖住個人檔案並取得目前的頭像、封面媒體（換掉時要釋出舊的）。
-- name: LockProfileMedia :one
SELECT avatar_media_id, banner_media_id FROM profiles WHERE user_id = $1 FOR UPDATE;

-- name: SetAvatar :one
UPDATE profiles
SET avatar_url = @avatar_url, avatar_media_id = sqlc.narg('media_id'), updated_at = @updated_at
WHERE user_id = @user_id
RETURNING *;

-- name: InsertReleasedMedia :exec
INSERT INTO released_media (media_id, user_id) VALUES (@media_id, @user_id) ON CONFLICT DO NOTHING;

-- name: IsReleasedMedia :one
SELECT EXISTS (SELECT 1 FROM released_media WHERE media_id = $1);

-- name: DeleteReleasedMediaOfUser :exec
DELETE FROM released_media WHERE user_id = $1;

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
SET banner_url = @banner_url, banner_media_id = sqlc.narg('media_id'), updated_at = @updated_at
WHERE user_id = @user_id
RETURNING *;
