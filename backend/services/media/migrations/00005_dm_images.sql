-- +goose Up
-- 私訊圖片（purpose 6）所屬的訊息與對話的另一方（由 DirectMessageSent 事件設定）；NULL 表示尚未使用。
-- 任一方刪除帳號時對話整個刪除，連同對方傳的圖片（dm_peer_id）。
ALTER TABLE media ADD COLUMN dm_message_id BIGINT, ADD COLUMN dm_peer_id BIGINT;
CREATE INDEX media_dm_peer_idx ON media (dm_peer_id) WHERE dm_peer_id IS NOT NULL;

-- 清除沒有用上的貼文與私訊媒體
DROP INDEX media_unattached_idx;
CREATE INDEX media_unattached_idx ON media (created_at)
    WHERE (purpose IN (2, 3, 4) AND tweet_id IS NULL) OR (purpose = 6 AND dm_message_id IS NULL);

-- +goose Down
DROP INDEX media_unattached_idx;
CREATE INDEX media_unattached_idx ON media (created_at) WHERE purpose IN (2, 3, 4) AND tweet_id IS NULL;
DROP INDEX media_dm_peer_idx;
ALTER TABLE media DROP COLUMN dm_peer_id, DROP COLUMN dm_message_id;
