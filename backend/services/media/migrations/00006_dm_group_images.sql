-- +goose Up
-- 群組私訊的圖片：記錄群組（DirectMessageSent.group_id），群組刪除時一起刪除。群組圖片沒有 dm_peer_id。
ALTER TABLE media ADD COLUMN dm_group_id BIGINT;
CREATE INDEX media_dm_group_idx ON media (dm_group_id) WHERE dm_group_id IS NOT NULL;
-- 之前的群組圖片以 0 記錄在 dm_peer_id（不知道群組，群組刪除時不會一起刪除）。
UPDATE media SET dm_peer_id = NULL WHERE dm_peer_id = 0;

-- 已刪除的群組（DirectMessageGroupDeleted）：之後才處理到的 DirectMessageSent 的圖片直接刪除。
CREATE TABLE deleted_dm_groups (
    group_id   BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_dm_groups;
DROP INDEX media_dm_group_idx;
ALTER TABLE media DROP COLUMN dm_group_id;
