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

-- 追蹤清單與追蹤請求都略過停權的帳號。
-- name: ListFollowers :many
SELECT follower_id AS user_id, id FROM follows
WHERE followee_id = @user_id AND id < @before_id
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = follows.follower_id)
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListFollowing :many
SELECT followee_id AS user_id, id FROM follows
WHERE follower_id = @user_id AND id < @before_id
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = follows.followee_id)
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

-- 推薦追蹤共同的排除條件：自己、已追蹤、任一方向封鎖、自己靜音的人、已送出追蹤請求的人、停權的帳號、略過的人。
-- 你最近追蹤的 200 人、各自最近追蹤的人當中（每人最多 200 個符合條件的），依你追蹤的人中有幾位在追蹤他排序（同數時追蹤者多的在前）。
-- name: SuggestFollowedByFollowing :many
WITH mine AS (
    SELECT followee_id, id FROM follows WHERE follower_id = @user_id ORDER BY id DESC LIMIT 200
)
SELECT f2.followee_id::BIGINT AS user_id,
       count(*)::INT AS followed_by_count,
       (array_agg(mine.followee_id ORDER BY mine.id DESC))[1:2]::BIGINT[] AS followed_by
FROM mine
CROSS JOIN LATERAL (
    SELECT f.followee_id FROM follows f
    WHERE f.follower_id = mine.followee_id AND f.followee_id <> @user_id
      AND NOT EXISTS (SELECT 1 FROM follows x WHERE x.follower_id = @user_id AND x.followee_id = f.followee_id)
      AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id = @user_id AND b.blocked_id = f.followee_id)
                                               OR (b.blocker_id = f.followee_id AND b.blocked_id = @user_id))
      AND NOT EXISTS (SELECT 1 FROM mutes m WHERE m.muter_id = @user_id AND m.muted_id = f.followee_id)
      AND NOT EXISTS (SELECT 1 FROM follow_requests r WHERE r.requester_id = @user_id AND r.target_id = f.followee_id)
      AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = f.followee_id)
      AND NOT EXISTS (SELECT 1 FROM suggestion_dismissals d WHERE d.dismisser_id = @user_id AND d.dismissed_id = f.followee_id)
    ORDER BY f.id DESC
    LIMIT 200
) f2
LEFT JOIN user_counts c ON c.user_id = f2.followee_id
GROUP BY f2.followee_id, c.followers_count
ORDER BY count(*) DESC, COALESCE(c.followers_count, 0) DESC, f2.followee_id DESC
LIMIT @max_rows;

-- 追蹤你、你還沒回追的人，最近追蹤的在前。
-- name: SuggestFollowers :many
SELECT f.follower_id AS user_id FROM follows f
WHERE f.followee_id = @user_id
  AND NOT EXISTS (SELECT 1 FROM follows x WHERE x.follower_id = @user_id AND x.followee_id = f.follower_id)
  AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id = @user_id AND b.blocked_id = f.follower_id)
                                           OR (b.blocker_id = f.follower_id AND b.blocked_id = @user_id))
  AND NOT EXISTS (SELECT 1 FROM mutes m WHERE m.muter_id = @user_id AND m.muted_id = f.follower_id)
  AND NOT EXISTS (SELECT 1 FROM follow_requests r WHERE r.requester_id = @user_id AND r.target_id = f.follower_id)
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = f.follower_id)
  AND NOT EXISTS (SELECT 1 FROM suggestion_dismissals d WHERE d.dismisser_id = @user_id AND d.dismissed_id = f.follower_id)
ORDER BY f.id DESC
LIMIT @max_rows;

-- 追蹤者最多的帳號（仍存在的使用者）。
-- name: SuggestPopular :many
SELECT c.user_id FROM user_counts c
WHERE c.followers_count > 0 AND c.user_id <> @user_id
  AND EXISTS (SELECT 1 FROM known_users k WHERE k.user_id = c.user_id)
  AND NOT EXISTS (SELECT 1 FROM follows x WHERE x.follower_id = @user_id AND x.followee_id = c.user_id)
  AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id = @user_id AND b.blocked_id = c.user_id)
                                           OR (b.blocker_id = c.user_id AND b.blocked_id = @user_id))
  AND NOT EXISTS (SELECT 1 FROM mutes m WHERE m.muter_id = @user_id AND m.muted_id = c.user_id)
  AND NOT EXISTS (SELECT 1 FROM follow_requests r WHERE r.requester_id = @user_id AND r.target_id = c.user_id)
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = c.user_id)
  AND NOT EXISTS (SELECT 1 FROM suggestion_dismissals d WHERE d.dismisser_id = @user_id AND d.dismissed_id = c.user_id)
ORDER BY c.followers_count DESC, c.user_id
LIMIT @max_rows;

-- 略過的推薦。再次略過時更新 id，重新算作最近略過的。

-- name: UpsertSuggestionDismissal :exec
INSERT INTO suggestion_dismissals (dismisser_id, dismissed_id, id, created_at) VALUES (@dismisser_id, @dismissed_id, @id, @created_at)
ON CONFLICT (dismisser_id, dismissed_id) DO UPDATE SET id = EXCLUDED.id, created_at = EXCLUDED.created_at;

-- 只保留最近略過的 keep 筆（skip = keep - 1：第 keep 新的那筆之前的都刪除）。
-- name: PruneSuggestionDismissals :exec
DELETE FROM suggestion_dismissals AS o
WHERE o.dismisser_id = sqlc.arg(user_id)
  AND o.id < (SELECT d.id FROM suggestion_dismissals d WHERE d.dismisser_id = sqlc.arg(user_id) ORDER BY d.id DESC OFFSET sqlc.arg(skip) LIMIT 1);

-- name: DeleteSuggestionDismissalsOfUser :exec
DELETE FROM suggestion_dismissals WHERE dismisser_id = @user_id OR dismissed_id = @user_id;

-- 受保護的帳號與追蹤請求。
-- Follow 以 FOR SHARE 鎖住受保護的標記：改為公開（刪除標記並核准所有請求）會等進行中的請求寫入完成，不會漏掉請求。

-- name: LockProtected :one
SELECT EXISTS (SELECT 1 FROM protected_users WHERE user_id = @user_id FOR SHARE);

-- name: IsProtected :one
SELECT EXISTS (SELECT 1 FROM protected_users WHERE user_id = @user_id);

-- name: InsertProtected :execrows
INSERT INTO protected_users (user_id) VALUES (@user_id) ON CONFLICT DO NOTHING;

-- name: DeleteProtected :execrows
DELETE FROM protected_users WHERE user_id = @user_id;

-- name: ProtectedAmong :many
SELECT user_id FROM protected_users WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: IsFollowing :one
SELECT EXISTS (SELECT 1 FROM follows WHERE follower_id = @follower_id AND followee_id = @followee_id);

-- name: InsertFollowRequest :execrows
INSERT INTO follow_requests (requester_id, target_id, id, created_at) VALUES (@requester_id, @target_id, @id, @created_at)
ON CONFLICT DO NOTHING;

-- name: DeleteFollowRequest :execrows
DELETE FROM follow_requests WHERE requester_id = @requester_id AND target_id = @target_id;

-- name: DeleteFollowRequestsBetween :exec
DELETE FROM follow_requests
WHERE (requester_id = @a AND target_id = @b) OR (requester_id = @b AND target_id = @a);

-- name: ListFollowRequests :many
SELECT requester_id AS user_id, id FROM follow_requests
WHERE target_id = @user_id AND id < @before_id
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = follow_requests.requester_id)
ORDER BY id DESC
LIMIT @max_rows;

-- 改為公開時核准：所有請求，舊的在前。
-- name: AllFollowRequestsTo :many
SELECT requester_id FROM follow_requests WHERE target_id = @user_id ORDER BY id;

-- name: DeleteFollowRequestsTo :exec
DELETE FROM follow_requests WHERE target_id = @user_id;

-- name: RequestedAmong :many
SELECT target_id FROM follow_requests WHERE requester_id = @user_id AND target_id = ANY(@user_ids::BIGINT[]);

-- name: RequestedByAmong :many
SELECT requester_id FROM follow_requests WHERE target_id = @user_id AND requester_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteFollowRequestsOfUser :exec
DELETE FROM follow_requests WHERE requester_id = @user_id OR target_id = @user_id;

-- name: DeleteProtectedOfUser :exec
DELETE FROM protected_users WHERE user_id = @user_id;

-- name: InsertSuspended :exec
INSERT INTO suspended_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteSuspended :exec
DELETE FROM suspended_users WHERE user_id = $1;
