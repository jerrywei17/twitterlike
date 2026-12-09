-- name: InsertMessage :exec
INSERT INTO messages (user_low, user_high, id, sender_id, text, created_at)
VALUES (@user_low, @user_high, @id, @sender_id, @text, @created_at);

-- 傳送時更新兩位參與者的最新訊息；傳送者自己的訊息視為已讀。
-- is_request 只會由 true 變成 false：已在收件匣的對話不會變回請求。
-- name: UpsertParticipant :exec
INSERT INTO participants (user_id, peer_id, last_message_id, last_read_message_id, is_request)
VALUES (@user_id, @peer_id, @message_id::BIGINT, CASE WHEN @is_sender::BOOLEAN THEN @message_id::BIGINT ELSE 0 END, @is_request)
ON CONFLICT (user_id, peer_id) DO UPDATE SET
    last_message_id      = GREATEST(participants.last_message_id, EXCLUDED.last_message_id),
    last_read_message_id = GREATEST(participants.last_read_message_id, EXCLUDED.last_read_message_id),
    is_request           = participants.is_request AND EXCLUDED.is_request;

-- name: GetParticipant :one
SELECT last_read_message_id, is_request FROM participants WHERE user_id = @user_id AND peer_id = @peer_id;

-- 對方是否曾傳訊息給 user_id（決定 user_id 能不能回覆）。
-- name: HasMessageFrom :one
SELECT EXISTS (
    SELECT 1 FROM messages WHERE user_low = @user_low AND user_high = @user_high AND sender_id = @sender_id
);

-- 對話列表與未讀對話數略過對方已停權的對話。列表依最新訊息排序，不含自己刪除的對話（在有更新的訊息前）；
-- 顯示的最後一則是自己看得到的最新一則（shown_id 為 0 表示都刪除了）。
-- name: ListConversations :many
SELECT p.peer_id, p.last_message_id, p.last_read_message_id,
       COALESCE(lm.id, 0)::BIGINT AS shown_id, COALESCE(lm.sender_id, 0)::BIGINT AS sender_id,
       COALESCE(lm.text, '')::TEXT AS text, COALESCE(lm.created_at, 'epoch')::TIMESTAMPTZ AS created_at, lm.unsent_at,
       EXISTS (SELECT 1 FROM muted mu WHERE mu.user_id = p.user_id AND mu.muted_id = p.peer_id) AS muted
FROM participants p
LEFT JOIN LATERAL (
    SELECT m.id, m.sender_id, m.text, m.created_at, m.unsent_at FROM messages m
    WHERE m.user_low = least(p.user_id, p.peer_id) AND m.user_high = greatest(p.user_id, p.peer_id)
      AND m.id > p.cleared_message_id
      AND NOT EXISTS (SELECT 1 FROM hidden_messages h WHERE h.user_id = p.user_id AND h.message_id = m.id)
    ORDER BY m.id DESC
    LIMIT 1
) lm ON true
WHERE p.user_id = @user_id AND p.is_request = @requests AND p.last_message_id < @before_id AND p.last_message_id > p.cleared_message_id
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = p.peer_id)
ORDER BY p.last_message_id DESC
LIMIT @max_rows;

-- 每個對話中對方傳來、尚未讀的訊息數（各自上限 @max_count）。
-- name: UnreadCounts :many
SELECT p.peer_id, (
    SELECT count(*) FROM (
        SELECT 1 FROM messages m
        WHERE m.user_low = least(p.user_id, p.peer_id) AND m.user_high = greatest(p.user_id, p.peer_id)
          AND m.id > p.last_read_message_id AND m.sender_id = p.peer_id AND m.unsent_at IS NULL
        LIMIT @max_count
    ) s
)::INT AS unread
FROM participants p
WHERE p.user_id = @user_id AND p.peer_id = ANY(@peer_ids::BIGINT[]);

-- viewer 看得到的訊息：不含自己刪除的單則訊息與刪除對話之前的訊息。
-- name: ListMessages :many
SELECT m.* FROM messages m
WHERE m.user_low = @user_low AND m.user_high = @user_high AND m.id < @before_id
  AND m.id > COALESCE((SELECT p.cleared_message_id FROM participants p WHERE p.user_id = @viewer_id AND p.peer_id = @peer_id), 0)
  AND NOT EXISTS (SELECT 1 FROM hidden_messages h WHERE h.user_id = @viewer_id AND h.message_id = m.id)
ORDER BY m.id DESC
LIMIT @max_rows;

-- 已讀位置只會前進，且不超過最新一則。
-- name: AdvanceRead :execrows
UPDATE participants
SET last_read_message_id = least(@up_to_id::BIGINT, last_message_id), read_at = now()
WHERE user_id = @user_id AND peer_id = @peer_id AND last_read_message_id < least(@up_to_id::BIGINT, last_message_id);

-- 有對方傳來、未讀、未收回的訊息的對話數。
-- name: CountUnreadConversations :one
SELECT count(*) FROM (
    SELECT 1 FROM participants p
    WHERE p.user_id = @user_id AND p.last_message_id > p.last_read_message_id AND NOT p.is_request
      AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = p.peer_id)
      AND NOT EXISTS (SELECT 1 FROM muted mu WHERE mu.user_id = p.user_id AND mu.muted_id = p.peer_id)
      AND EXISTS (
          SELECT 1 FROM messages m
          WHERE m.user_low = least(p.user_id, p.peer_id) AND m.user_high = greatest(p.user_id, p.peer_id)
            AND m.id > p.last_read_message_id AND m.sender_id = p.peer_id AND m.unsent_at IS NULL
      )
    LIMIT @max_count
) s;

-- 收件匣狀態：最新訊息 ID、對方們最後一次已讀的時間（微秒）。
-- name: InboxState :one
SELECT
    COALESCE((SELECT max(p1.last_message_id) FROM participants p1 WHERE p1.user_id = @user_id::BIGINT), 0)::BIGINT AS latest_message_id,
    COALESCE((SELECT (extract(epoch FROM max(p2.read_at)) * 1000000)::BIGINT FROM participants p2
              WHERE p2.peer_id = @user_id::BIGINT), 0)::BIGINT AS read_version,
    COALESCE((SELECT (extract(epoch FROM max(p3.changed_at)) * 1000000)::BIGINT FROM participants p3
              WHERE p3.user_id = @user_id::BIGINT), 0)::BIGINT AS change_version;

-- name: DeleteMessagesOfUser :execrows
DELETE FROM messages
WHERE (user_low, user_high, id) IN (
    SELECT m.user_low, m.user_high, m.id FROM messages m
    WHERE m.user_low = @user_id OR m.user_high = @user_id
    LIMIT @max_rows
);

-- name: DeleteParticipantsOfUser :exec
DELETE FROM participants WHERE user_id = @user_id OR peer_id = @user_id;

-- name: InsertSuspended :execrows
INSERT INTO suspended_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteSuspended :execrows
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

-- name: GetMessage :one
SELECT * FROM messages WHERE user_low = @user_low AND user_high = @user_high AND id = @id;

-- 收回：清除文字（圖片由 DeleteMediaOfMessage 刪除）。已收回的不更新。
-- name: UnsendMessage :one
UPDATE messages SET text = '', unsent_at = @unsent_at
WHERE user_low = @user_low AND user_high = @user_high AND id = @id AND unsent_at IS NULL
RETURNING *;

-- name: DeleteMediaOfMessage :many
DELETE FROM message_media WHERE message_id = @message_id RETURNING media_id;

-- name: TouchParticipant :exec
UPDATE participants SET changed_at = clock_timestamp() WHERE user_id = @user_id AND peer_id = @peer_id;

-- name: HideMessage :execrows
INSERT INTO hidden_messages (user_id, user_low, user_high, message_id)
VALUES (@user_id, @user_low, @user_high, @message_id)
ON CONFLICT DO NOTHING;

-- 刪除對話（只對自己）：清到目前最新一則，並標示為已讀。
-- name: ClearConversation :execrows
UPDATE participants
SET cleared_message_id   = last_message_id,
    read_at              = CASE WHEN last_read_message_id < last_message_id THEN now() ELSE read_at END,
    last_read_message_id = last_message_id,
    changed_at           = clock_timestamp()
WHERE user_id = @user_id AND peer_id = @peer_id AND cleared_message_id < last_message_id;

-- 別人傳給 user_id、還沒接受的訊息請求數（不含已刪除、對方停權、自己靜音的）。
-- name: CountRequests :one
SELECT count(*) FROM (
    SELECT 1 FROM participants p
    WHERE p.user_id = @user_id AND p.is_request AND p.last_message_id > p.cleared_message_id
      AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = p.peer_id)
      AND NOT EXISTS (SELECT 1 FROM muted mu WHERE mu.user_id = p.user_id AND mu.muted_id = p.peer_id)
    LIMIT @max_count
) s;

-- name: AcceptRequest :execrows
UPDATE participants SET is_request = false, changed_at = clock_timestamp()
WHERE user_id = @user_id AND peer_id = @peer_id AND is_request;

-- name: GetSettings :one
SELECT allow_message_requests FROM settings WHERE user_id = $1;

-- name: UpsertSettings :exec
INSERT INTO settings (user_id, allow_message_requests) VALUES (@user_id, @allow_message_requests)
ON CONFLICT (user_id) DO UPDATE SET allow_message_requests = EXCLUDED.allow_message_requests;

-- name: DeleteSettings :exec
DELETE FROM settings WHERE user_id = $1;

-- viewer 看得到的一則訊息（不含自己已刪除、刪除對話前的）。
-- name: GetVisibleMessage :one
SELECT m.* FROM messages m
WHERE m.user_low = @user_low AND m.user_high = @user_high AND m.id = @id
  AND m.id > COALESCE((SELECT p.cleared_message_id FROM participants p WHERE p.user_id = @viewer_id AND p.peer_id = @peer_id), 0)
  AND NOT EXISTS (SELECT 1 FROM hidden_messages h WHERE h.user_id = @viewer_id AND h.message_id = m.id);

-- name: UpsertTyping :exec
INSERT INTO typing (user_id, peer_id, expires_at) VALUES (@user_id, @peer_id, @expires_at)
ON CONFLICT (user_id, peer_id) DO UPDATE SET expires_at = EXCLUDED.expires_at;

-- name: DeleteTyping :exec
DELETE FROM typing WHERE user_id = @user_id AND peer_id = @peer_id;

-- 同一人其他已過期的列。
-- name: DeleteExpiredTypingBy :exec
DELETE FROM typing WHERE user_id = @user_id AND expires_at <= @now;

-- 正在輸入要給 peer_id 的人（未過期、對方未停權）。
-- name: ListTyping :many
SELECT t.user_id, t.expires_at FROM typing t
WHERE t.peer_id = @peer_id AND t.expires_at > @now
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = t.user_id)
ORDER BY t.user_id
LIMIT 50;

-- name: DeleteTypingOfUser :exec
DELETE FROM typing WHERE user_id = $1 OR peer_id = $1;

-- name: Mute :execrows
INSERT INTO muted (user_id, muted_id) VALUES (@user_id, @muted_id) ON CONFLICT DO NOTHING;

-- name: Unmute :execrows
DELETE FROM muted WHERE user_id = @user_id AND muted_id = @muted_id;

-- name: IsMuted :one
SELECT EXISTS (SELECT 1 FROM muted WHERE user_id = @user_id AND muted_id = @muted_id);

-- name: DeleteMutedOfUser :exec
DELETE FROM muted WHERE user_id = $1 OR muted_id = $1;

-- 收件匣狀態可能改變（未讀數）：通知 WatchInbox 重新計算。交易提交時才送出。
-- name: NotifyInbox :exec
SELECT pg_notify('dm_inbox', @user_id::TEXT);
