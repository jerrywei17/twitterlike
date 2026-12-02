-- name: AddKnownUser :exec
INSERT INTO known_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: IsKnownUser :one
SELECT EXISTS (SELECT 1 FROM known_users WHERE user_id = $1);

-- name: InsertFollow :execrows
INSERT INTO follows (follower_id, followee_id, id, created_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteFollow :execrows
DELETE FROM follows WHERE follower_id = $1 AND followee_id = $2;

-- 插入值用 GREATEST(delta, 0)：Postgres 會先對「待插入的列」檢查 CHECK，
-- 即使最後走 ON CONFLICT 更新，-1 的插入值也會直接違反 >= 0 的約束。

-- name: AddFollowersCount :one
INSERT INTO user_counts (user_id, followers_count) VALUES (@user_id, GREATEST(@delta::BIGINT, 0))
ON CONFLICT (user_id) DO UPDATE SET followers_count = user_counts.followers_count + @delta
RETURNING followers_count;

-- name: AddFollowingCount :one
INSERT INTO user_counts (user_id, following_count) VALUES (@user_id, GREATEST(@delta::BIGINT, 0))
ON CONFLICT (user_id) DO UPDATE SET following_count = user_counts.following_count + @delta
RETURNING following_count;

-- name: GetCounts :one
SELECT followers_count, following_count FROM user_counts WHERE user_id = $1;

-- name: ListFollowers :many
SELECT follower_id AS user_id, id FROM follows
WHERE followee_id = @user_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListFollowing :many
SELECT followee_id AS user_id, id FROM follows
WHERE follower_id = @user_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: FollowingAmong :many
SELECT followee_id FROM follows
WHERE follower_id = @user_id AND followee_id = ANY(@user_ids::BIGINT[]);

-- name: FollowersAmong :many
SELECT follower_id FROM follows
WHERE followee_id = @user_id AND follower_id = ANY(@user_ids::BIGINT[]);

-- 帳號刪除：先修正對方的計數，再刪除關係。

-- name: DecrementFollowingOfFollowers :exec
UPDATE user_counts c SET following_count = c.following_count - 1
FROM follows f
WHERE f.followee_id = @user_id AND c.user_id = f.follower_id;

-- name: DecrementFollowersOfFollowees :exec
UPDATE user_counts c SET followers_count = c.followers_count - 1
FROM follows f
WHERE f.follower_id = @user_id AND c.user_id = f.followee_id;

-- name: DeleteFollowsOfUser :exec
DELETE FROM follows WHERE follower_id = @user_id OR followee_id = @user_id;

-- name: DeleteUserCounts :exec
DELETE FROM user_counts WHERE user_id = $1;

-- name: DeleteKnownUser :exec
DELETE FROM known_users WHERE user_id = $1;

-- name: ListPopularFollowing :many
SELECT f.followee_id FROM follows f
JOIN user_counts c ON c.user_id = f.followee_id
WHERE f.follower_id = @user_id AND c.followers_count >= @min_followers;
