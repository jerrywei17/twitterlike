-- name: InsertNotification :exec
INSERT INTO notifications (id, recipient_id, type, actor_id, tweet_id, source_tweet_id, subject_id, moderation_action, about_tweet, about_direct_message, text, created_at)
VALUES (@id, @recipient_id, @type, @actor_id, @tweet_id, @source_tweet_id, @subject_id, @moderation_action, @about_tweet, @about_direct_message, @text, @created_at)
ON CONFLICT DO NOTHING;

-- name: DeleteNotification :exec
DELETE FROM notifications
WHERE recipient_id = @recipient_id AND type = @type AND actor_id = @actor_id AND tweet_id = @tweet_id AND subject_id = @subject_id;

-- name: DeleteNotificationsForSubject :exec
DELETE FROM notifications WHERE type = @type AND subject_id = @subject_id;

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

-- 略過收件者封鎖、靜音或被封鎖的行為者（解除靜音後恢復顯示），以及停權的行為者。
-- name: ListNotifications :many
SELECT n.* FROM notifications n
WHERE n.recipient_id = @recipient_id AND n.id < @before_id
  AND NOT EXISTS (SELECT 1 FROM hidden_actors h WHERE h.user_id = n.recipient_id AND h.actor_id = n.actor_id)
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = n.actor_id)
ORDER BY n.id DESC
LIMIT @max_rows;

-- name: GetLastReadID :one
SELECT COALESCE((SELECT last_read_id FROM read_state WHERE user_id = $1), 0)::BIGINT;

-- name: CountUnread :one
SELECT count(*) FROM (
    SELECT 1 FROM notifications n
    WHERE n.recipient_id = @recipient_id AND n.id > @last_read_id
      AND NOT EXISTS (SELECT 1 FROM hidden_actors h WHERE h.user_id = n.recipient_id AND h.actor_id = n.actor_id)
      AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = n.actor_id)
    LIMIT @max_count
) s;

-- name: LatestNotificationID :one
SELECT COALESCE(max(id), 0)::BIGINT FROM notifications WHERE recipient_id = $1;

-- 已讀位置只會前進。
-- name: AdvanceLastRead :exec
INSERT INTO read_state (user_id, last_read_id) VALUES (@user_id, @last_read_id)
ON CONFLICT (user_id) DO UPDATE SET last_read_id = GREATEST(read_state.last_read_id, EXCLUDED.last_read_id);

-- name: InsertHidden :exec
INSERT INTO hidden_actors (user_id, actor_id, reason) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: DeleteHidden :exec
DELETE FROM hidden_actors WHERE user_id = $1 AND actor_id = $2 AND reason = $3;

-- name: IsHidden :one
SELECT EXISTS (SELECT 1 FROM hidden_actors WHERE user_id = $1 AND actor_id = $2);

-- name: DeleteHiddenOfUser :exec
DELETE FROM hidden_actors WHERE user_id = @user_id OR actor_id = @user_id;

-- name: DeleteNotificationsBetween :exec
DELETE FROM notifications
WHERE (recipient_id = @a AND actor_id = @b) OR (recipient_id = @b AND actor_id = @a);

-- name: InsertSuspended :exec
INSERT INTO suspended_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteSuspended :exec
DELETE FROM suspended_users WHERE user_id = $1;
