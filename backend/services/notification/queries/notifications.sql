-- name: InsertNotification :exec
INSERT INTO notifications (id, recipient_id, type, actor_id, tweet_id, source_tweet_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT DO NOTHING;

-- name: DeleteNotification :exec
DELETE FROM notifications
WHERE recipient_id = @recipient_id AND type = @type AND actor_id = @actor_id AND tweet_id = @tweet_id;

-- name: DeleteNotificationsForTweet :exec
DELETE FROM notifications WHERE tweet_id = @tweet_id OR source_tweet_id = @tweet_id;

-- name: DeleteNotificationsOfUser :execrows
DELETE FROM notifications
WHERE id IN (
    SELECT n.id FROM notifications n WHERE n.recipient_id = @user_id
    UNION ALL
    SELECT n.id FROM notifications n WHERE n.actor_id = @user_id
    LIMIT @max_rows
);

-- name: DeleteReadState :exec
DELETE FROM read_state WHERE user_id = $1;

-- name: ListNotifications :many
SELECT * FROM notifications
WHERE recipient_id = @recipient_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: GetLastReadID :one
SELECT COALESCE((SELECT last_read_id FROM read_state WHERE user_id = $1), 0)::BIGINT;

-- name: CountUnread :one
SELECT count(*) FROM (
    SELECT 1 FROM notifications
    WHERE recipient_id = @recipient_id AND id > @last_read_id
    LIMIT @max_count
) s;

-- name: LatestNotificationID :one
SELECT COALESCE(max(id), 0)::BIGINT FROM notifications WHERE recipient_id = $1;

-- 已讀位置只會前進。
-- name: AdvanceLastRead :exec
INSERT INTO read_state (user_id, last_read_id) VALUES (@user_id, @last_read_id)
ON CONFLICT (user_id) DO UPDATE SET last_read_id = GREATEST(read_state.last_read_id, EXCLUDED.last_read_id);
