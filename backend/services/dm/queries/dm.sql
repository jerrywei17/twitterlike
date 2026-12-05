-- name: InsertMessage :exec
INSERT INTO messages (user_low, user_high, id, sender_id, text, created_at)
VALUES (@user_low, @user_high, @id, @sender_id, @text, @created_at);

-- 傳送時更新兩位參與者的最新訊息；傳送者自己的訊息視為已讀。
-- name: UpsertParticipant :exec
INSERT INTO participants (user_id, peer_id, last_message_id, last_read_message_id)
VALUES (@user_id, @peer_id, @message_id::BIGINT, CASE WHEN @is_sender::BOOLEAN THEN @message_id::BIGINT ELSE 0 END)
ON CONFLICT (user_id, peer_id) DO UPDATE SET
    last_message_id      = GREATEST(participants.last_message_id, EXCLUDED.last_message_id),
    last_read_message_id = GREATEST(participants.last_read_message_id, EXCLUDED.last_read_message_id);

-- name: GetLastRead :one
SELECT last_read_message_id FROM participants WHERE user_id = @user_id AND peer_id = @peer_id;

-- 對方是否曾傳訊息給 user_id（決定 user_id 能不能回覆）。
-- name: HasMessageFrom :one
SELECT EXISTS (
    SELECT 1 FROM messages WHERE user_low = @user_low AND user_high = @user_high AND sender_id = @sender_id
);

-- 對話列表與未讀對話數略過對方已停權的對話。
-- name: ListConversations :many
SELECT p.peer_id, p.last_message_id, p.last_read_message_id,
       m.sender_id, m.text, m.created_at
FROM participants p
JOIN messages m ON m.user_low = least(p.user_id, p.peer_id) AND m.user_high = greatest(p.user_id, p.peer_id) AND m.id = p.last_message_id
WHERE p.user_id = @user_id AND p.last_message_id < @before_id
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = p.peer_id)
ORDER BY p.last_message_id DESC
LIMIT @max_rows;

-- 每個對話中對方傳來、尚未讀的訊息數（各自上限 @max_count）。
-- name: UnreadCounts :many
SELECT p.peer_id, (
    SELECT count(*) FROM (
        SELECT 1 FROM messages m
        WHERE m.user_low = least(p.user_id, p.peer_id) AND m.user_high = greatest(p.user_id, p.peer_id)
          AND m.id > p.last_read_message_id AND m.sender_id = p.peer_id
        LIMIT @max_count
    ) s
)::INT AS unread
FROM participants p
WHERE p.user_id = @user_id AND p.peer_id = ANY(@peer_ids::BIGINT[]);

-- name: ListMessages :many
SELECT * FROM messages
WHERE user_low = @user_low AND user_high = @user_high AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- 已讀位置只會前進，且不超過最新一則。
-- name: AdvanceRead :execrows
UPDATE participants
SET last_read_message_id = least(@up_to_id::BIGINT, last_message_id), read_at = now()
WHERE user_id = @user_id AND peer_id = @peer_id AND last_read_message_id < least(@up_to_id::BIGINT, last_message_id);

-- name: CountUnreadConversations :one
SELECT count(*) FROM (
    SELECT 1 FROM participants p
    WHERE p.user_id = @user_id AND p.last_message_id > p.last_read_message_id
      AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = p.peer_id)
    LIMIT @max_count
) s;

-- 收件匣狀態：最新訊息 ID、對方們最後一次已讀的時間（微秒）。
-- name: InboxState :one
SELECT
    COALESCE((SELECT max(p1.last_message_id) FROM participants p1 WHERE p1.user_id = @user_id::BIGINT), 0)::BIGINT AS latest_message_id,
    COALESCE((SELECT (extract(epoch FROM max(p2.read_at)) * 1000000)::BIGINT FROM participants p2
              WHERE p2.peer_id = @user_id::BIGINT), 0)::BIGINT AS read_version;

-- name: DeleteMessagesOfUser :execrows
DELETE FROM messages
WHERE (user_low, user_high, id) IN (
    SELECT m.user_low, m.user_high, m.id FROM messages m
    WHERE m.user_low = @user_id OR m.user_high = @user_id
    LIMIT @max_rows
);

-- name: DeleteParticipantsOfUser :exec
DELETE FROM participants WHERE user_id = @user_id OR peer_id = @user_id;

-- name: InsertSuspended :exec
INSERT INTO suspended_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteSuspended :exec
DELETE FROM suspended_users WHERE user_id = $1;

-- name: IsSuspended :one
SELECT EXISTS (SELECT 1 FROM suspended_users WHERE user_id = $1);

-- name: InsertMessageMedia :exec
INSERT INTO message_media (user_low, user_high, message_id, position, media_id, alt_text, width, height)
VALUES (@user_low, @user_high, @message_id, @position, @media_id, @alt_text, @width, @height);

-- name: ListMediaOfMessages :many
SELECT message_id, position, media_id, alt_text, width, height FROM message_media
WHERE message_id = ANY(@message_ids::BIGINT[])
ORDER BY message_id, position;
