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

-- 封鎖與追蹤在同一對使用者上互斥：兩者都先取得這對使用者的交易鎖。
-- name: LockPair :exec
SELECT pg_advisory_xact_lock(hashtextextended(
    'pair:' || least(@a::BIGINT, @b::BIGINT)::text || ':' || greatest(@a::BIGINT, @b::BIGINT)::text, 0));

-- name: BlockedEitherWay :one
SELECT EXISTS (
    SELECT 1 FROM blocks
    WHERE (blocker_id = @a AND blocked_id = @b) OR (blocker_id = @b AND blocked_id = @a)
);

-- name: InsertBlock :execrows
INSERT INTO blocks (blocker_id, blocked_id, id, created_at) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteBlock :execrows
DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2;

-- name: CountBlocks :one
SELECT count(*) FROM blocks WHERE blocker_id = $1;

-- name: InsertMute :execrows
INSERT INTO mutes (muter_id, muted_id, id, created_at) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteMute :execrows
DELETE FROM mutes WHERE muter_id = $1 AND muted_id = $2;

-- name: CountMutes :one
SELECT count(*) FROM mutes WHERE muter_id = $1;

-- name: ListBlocked :many
SELECT blocked_id AS user_id, id FROM blocks
WHERE blocker_id = @user_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListMuted :many
SELECT muted_id AS user_id, id FROM mutes
WHERE muter_id = @user_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: BlockingAmong :many
SELECT blocked_id FROM blocks WHERE blocker_id = @user_id AND blocked_id = ANY(@user_ids::BIGINT[]);

-- name: BlockedByAmong :many
SELECT blocker_id FROM blocks WHERE blocked_id = @user_id AND blocker_id = ANY(@user_ids::BIGINT[]);

-- name: MutingAmong :many
SELECT muted_id FROM mutes WHERE muter_id = @user_id AND muted_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteBlocksOfUser :exec
DELETE FROM blocks WHERE blocker_id = @user_id OR blocked_id = @user_id;

-- name: DeleteMutesOfUser :exec
DELETE FROM mutes WHERE muter_id = @user_id OR muted_id = @user_id;
