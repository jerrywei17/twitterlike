-- name: InsertGroup :exec
INSERT INTO groups (id, name, last_message_id, created_at) VALUES (@id, @name, @last_message_id, @created_at);

-- name: LockGroup :one
SELECT * FROM groups WHERE id = $1 FOR UPDATE;

-- name: GetGroup :one
SELECT * FROM groups WHERE id = $1;

-- name: RenameGroup :exec
UPDATE groups SET name = @name WHERE id = @id;

-- name: BumpGroup :exec
UPDATE groups SET last_message_id = GREATEST(last_message_id, @message_id::BIGINT) WHERE id = @id;

-- name: DeleteGroup :exec
DELETE FROM groups WHERE id = $1;

-- name: InsertGroupMember :exec
INSERT INTO group_members (group_id, user_id, is_admin, joined_message_id, joined_at, last_read_message_id)
VALUES (@group_id, @user_id, @is_admin, @joined_message_id, @joined_at, @last_read_message_id);

-- name: GetGroupMember :one
SELECT * FROM group_members WHERE group_id = @group_id AND user_id = @user_id;

-- name: ListGroupMembers :many
SELECT * FROM group_members WHERE group_id = $1 ORDER BY joined_message_id, user_id;

-- name: ListMembersOfGroups :many
SELECT * FROM group_members WHERE group_id = ANY(@group_ids::BIGINT[]) ORDER BY group_id, joined_message_id, user_id;

-- name: DeleteGroupMember :execrows
DELETE FROM group_members WHERE group_id = @group_id AND user_id = @user_id;

-- name: SetGroupAdmin :execrows
UPDATE group_members SET is_admin = @is_admin WHERE group_id = @group_id AND user_id = @user_id AND is_admin <> @is_admin;

-- name: CountGroupMembers :one
SELECT count(*) FROM group_members WHERE group_id = $1;

-- 傳送者自己的訊息視為已讀。
-- name: AdvanceGroupReadOnSend :exec
UPDATE group_members SET last_read_message_id = @message_id, read_at = now()
WHERE group_id = @group_id AND user_id = @user_id AND last_read_message_id < @message_id;

-- 已讀位置只會前進，且不超過群組最新一則。
-- name: AdvanceGroupRead :execrows
UPDATE group_members gm
SET last_read_message_id = least(@up_to_id::BIGINT, g.last_message_id), read_at = now()
FROM groups g
WHERE g.id = gm.group_id AND gm.group_id = @group_id AND gm.user_id = @user_id
  AND gm.last_read_message_id < least(@up_to_id::BIGINT, g.last_message_id);

-- 群組有新訊息、成員已讀時通知所有成員（交易提交時送出）。
-- name: NotifyGroupMembers :exec
SELECT pg_notify('dm_inbox', user_id::TEXT) FROM group_members WHERE group_id = $1;

-- name: InsertGroupMessage :exec
INSERT INTO group_messages (group_id, id, sender_id, kind, target_ids, text, created_at)
VALUES (@group_id, @id, @sender_id, @kind, @target_ids, @text, @created_at);

-- viewer 看得到的訊息：加入之後、刪除對話之後、自己沒刪除、傳送者未停權（系統訊息不看停權）。
-- name: ListGroupMessages :many
SELECT m.* FROM group_messages m
JOIN group_members gm ON gm.group_id = m.group_id AND gm.user_id = @viewer_id
WHERE m.group_id = @group_id AND m.id < @before_id AND m.id >= gm.joined_message_id AND m.id > gm.cleared_message_id
  AND NOT EXISTS (SELECT 1 FROM group_hidden_messages h WHERE h.user_id = @viewer_id AND h.message_id = m.id)
  AND NOT (m.kind = 0 AND EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = m.sender_id))
ORDER BY m.id DESC
LIMIT @max_rows;

-- name: InsertGroupMessageMedia :exec
INSERT INTO group_message_media (group_id, message_id, position, media_id, alt_text, width, height)
VALUES (@group_id, @message_id, @position, @media_id, @alt_text, @width, @height);

-- name: ListMediaOfGroupMessages :many
SELECT message_id, position, media_id, alt_text, width, height FROM group_message_media
WHERE message_id = ANY(@message_ids::BIGINT[])
ORDER BY message_id, position;

-- name: InsertMediaUse :exec
INSERT INTO media_uses (media_id) VALUES ($1);

-- user_id 的群組對話（依最新訊息排序）與自己看得到的最新一則（shown_id 為 0 表示沒有）。
-- name: ListGroupConversations :many
SELECT g.id, g.name, g.last_message_id, g.created_at, gm.last_read_message_id,
       COALESCE(lm.id, 0)::BIGINT AS shown_id, COALESCE(lm.sender_id, 0)::BIGINT AS sender_id,
       COALESCE(lm.kind, 0)::SMALLINT AS kind, COALESCE(lm.target_ids, '{}')::BIGINT[] AS target_ids,
       COALESCE(lm.text, '')::TEXT AS text, COALESCE(lm.created_at, 'epoch')::TIMESTAMPTZ AS msg_created_at, lm.unsent_at
FROM group_members gm
JOIN groups g ON g.id = gm.group_id
LEFT JOIN LATERAL (
    SELECT m.id, m.sender_id, m.kind, m.target_ids, m.text, m.created_at, m.unsent_at FROM group_messages m
    WHERE m.group_id = g.id AND m.id >= gm.joined_message_id AND m.id > gm.cleared_message_id
      AND NOT EXISTS (SELECT 1 FROM group_hidden_messages h WHERE h.user_id = gm.user_id AND h.message_id = m.id)
      AND NOT (m.kind = 0 AND EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = m.sender_id))
    ORDER BY m.id DESC
    LIMIT 1
) lm ON true
WHERE gm.user_id = @user_id AND g.last_message_id < @before_id AND g.last_message_id > gm.cleared_message_id
ORDER BY g.last_message_id DESC
LIMIT @max_rows;

-- 每個群組中別人傳來、尚未讀的一般訊息數（各自上限 @max_count；系統訊息、已停權成員的訊息不算）。
-- name: GroupUnreadCounts :many
SELECT gm.group_id, (
    SELECT count(*) FROM (
        SELECT 1 FROM group_messages m
        WHERE m.group_id = gm.group_id AND m.id > gm.last_read_message_id AND m.id >= gm.joined_message_id
          AND m.kind = 0 AND m.sender_id <> gm.user_id AND m.unsent_at IS NULL
          AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = m.sender_id)
        LIMIT @max_count
    ) s
)::INT AS unread
FROM group_members gm
WHERE gm.user_id = @user_id AND gm.group_id = ANY(@group_ids::BIGINT[]);

-- name: CountUnreadGroups :one
SELECT count(*) FROM (
    SELECT 1 FROM group_members gm
    JOIN groups g ON g.id = gm.group_id
    WHERE gm.user_id = @user_id AND g.last_message_id > gm.last_read_message_id
      AND EXISTS (
          SELECT 1 FROM group_messages m
          WHERE m.group_id = gm.group_id AND m.id > gm.last_read_message_id AND m.id >= gm.joined_message_id
            AND m.kind = 0 AND m.sender_id <> gm.user_id AND m.unsent_at IS NULL
            AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = m.sender_id)
      )
    LIMIT @max_count
) s;

-- 群組部分的收件匣狀態：最新訊息、其他成員最後一次已讀的時間、自己的變更時間（微秒）。
-- name: GroupInboxState :one
SELECT
    COALESCE((SELECT max(g.last_message_id) FROM group_members gm JOIN groups g ON g.id = gm.group_id
              WHERE gm.user_id = @user_id::BIGINT), 0)::BIGINT AS latest_message_id,
    COALESCE((SELECT (extract(epoch FROM max(o.read_at)) * 1000000)::BIGINT
              FROM group_members me JOIN group_members o ON o.group_id = me.group_id AND o.user_id <> me.user_id
              WHERE me.user_id = @user_id::BIGINT), 0)::BIGINT AS read_version,
    COALESCE((SELECT (extract(epoch FROM greatest(
                  (SELECT max(gm.changed_at) FROM group_members gm WHERE gm.user_id = @user_id::BIGINT),
                  (SELECT ic.changed_at FROM inbox_changes ic WHERE ic.user_id = @user_id::BIGINT)
              )) * 1000000)::BIGINT), 0)::BIGINT AS change_version;

-- 由刪除成員列的 trigger 通知（同一交易）。
-- name: TouchInbox :exec
INSERT INTO inbox_changes (user_id, changed_at) VALUES ($1, clock_timestamp())
ON CONFLICT (user_id) DO UPDATE SET changed_at = EXCLUDED.changed_at;

-- name: DeleteInboxChanges :exec
DELETE FROM inbox_changes WHERE user_id = $1;

-- name: GetGroupMessage :one
SELECT * FROM group_messages WHERE group_id = @group_id AND id = @id;

-- viewer 看得到的一則訊息：加入之後、刪除對話之後、自己沒刪除、傳送者未停權（系統訊息不看停權）。
-- name: GetVisibleGroupMessage :one
SELECT m.* FROM group_messages m
JOIN group_members gm ON gm.group_id = m.group_id AND gm.user_id = @viewer_id
WHERE m.group_id = @group_id AND m.id = @id AND m.id >= gm.joined_message_id AND m.id > gm.cleared_message_id
  AND NOT EXISTS (SELECT 1 FROM group_hidden_messages h WHERE h.user_id = @viewer_id AND h.message_id = m.id)
  AND NOT (m.kind = 0 AND EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = m.sender_id));

-- 收回：清除文字（圖片由 DeleteMediaOfGroupMessage 刪除）。系統訊息、已收回的不更新。
-- name: UnsendGroupMessage :one
UPDATE group_messages SET text = '', unsent_at = @unsent_at
WHERE group_id = @group_id AND id = @id AND kind = 0 AND unsent_at IS NULL
RETURNING *;

-- name: DeleteMediaOfGroupMessage :many
DELETE FROM group_message_media WHERE group_id = @group_id AND message_id = @message_id RETURNING media_id;

-- 群組的訊息有變動（收回、成員刪除帳號、停權）：所有成員的 change_version 前進（trigger 通知各自的 WatchInbox）。
-- name: TouchGroupMembers :exec
UPDATE group_members SET changed_at = clock_timestamp() WHERE group_id = $1;

-- name: TouchGroupMember :exec
UPDATE group_members SET changed_at = clock_timestamp() WHERE group_id = @group_id AND user_id = @user_id;

-- name: HideGroupMessage :execrows
INSERT INTO group_hidden_messages (user_id, group_id, message_id) VALUES (@user_id, @group_id, @message_id)
ON CONFLICT DO NOTHING;

-- 刪除對話（只對自己）：清到目前最新一則，並標示為已讀。
-- name: ClearGroupConversation :execrows
UPDATE group_members gm
SET cleared_message_id   = g.last_message_id,
    read_at              = CASE WHEN gm.last_read_message_id < g.last_message_id THEN now() ELSE gm.read_at END,
    last_read_message_id = greatest(gm.last_read_message_id, g.last_message_id),
    changed_at           = clock_timestamp()
FROM groups g
WHERE g.id = gm.group_id AND gm.group_id = @group_id AND gm.user_id = @user_id AND gm.cleared_message_id < g.last_message_id;

-- name: UpsertGroupTyping :exec
INSERT INTO group_typing (group_id, user_id, expires_at) VALUES (@group_id, @user_id, @expires_at)
ON CONFLICT (group_id, user_id) DO UPDATE SET expires_at = EXCLUDED.expires_at;

-- name: DeleteGroupTyping :execrows
DELETE FROM group_typing WHERE group_id = @group_id AND user_id = @user_id;

-- name: DeleteExpiredGroupTypingBy :exec
DELETE FROM group_typing WHERE user_id = @user_id AND expires_at <= @now;

-- viewer 所在群組中正在輸入的其他成員（未過期、未停權）。
-- name: ListGroupTyping :many
SELECT t.group_id, t.user_id, t.expires_at FROM group_typing t
JOIN group_members gm ON gm.group_id = t.group_id AND gm.user_id = @viewer_id
WHERE t.user_id <> @viewer_id AND t.expires_at > @now
  AND EXISTS (SELECT 1 FROM group_members o WHERE o.group_id = t.group_id AND o.user_id = t.user_id)
  AND NOT EXISTS (SELECT 1 FROM suspended_users s WHERE s.user_id = t.user_id)
ORDER BY t.group_id, t.user_id
LIMIT 50;

-- name: DeleteGroupTypingOfUser :exec
DELETE FROM group_typing WHERE user_id = $1;

-- name: ListGroupsOfUser :many
SELECT group_id FROM group_members WHERE user_id = $1 ORDER BY group_id;

-- 刪除帳號：分批刪除他傳的一般訊息（圖片列 cascade；檔案由 media 依 UserDeleted 刪除），回傳涉及的群組。
-- name: DeleteGroupMessagesOfUser :many
DELETE FROM group_messages
WHERE (group_id, id) IN (
    SELECT m.group_id, m.id FROM group_messages m WHERE m.sender_id = @user_id AND m.kind = 0 LIMIT @max_rows
)
RETURNING group_id;

-- name: DeleteGroupHiddenOfUser :exec
DELETE FROM group_hidden_messages WHERE user_id = $1;

-- 停權狀態改變：他所在群組的其他成員的 change_version 前進（他的訊息隱藏或恢復）。
-- name: TouchCoMembers :exec
UPDATE group_members o SET changed_at = clock_timestamp()
WHERE o.group_id IN (SELECT gm.group_id FROM group_members gm WHERE gm.user_id = @user_id) AND o.user_id <> @user_id;

-- name: IsGroupMessageHidden :one
SELECT EXISTS (SELECT 1 FROM group_hidden_messages WHERE user_id = @user_id AND group_id = @group_id AND message_id = @message_id);
