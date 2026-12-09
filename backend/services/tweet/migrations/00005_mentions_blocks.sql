-- +goose Up
-- @提及：每次出現一筆，mention_user_ids[i] 對應 mention_ranges[2i]、[2i+1]（code point 的 [start, end)）。
ALTER TABLE tweets
    ADD COLUMN mention_user_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN mention_ranges   INT[]    NOT NULL DEFAULT '{}';

-- graph 服務封鎖關係的副本（由 UserBlocked / UserUnblocked 事件維護），用於擋下互動與隱藏貼文。
CREATE TABLE blocks (
    blocker_id BIGINT NOT NULL,
    blocked_id BIGINT NOT NULL,
    PRIMARY KEY (blocker_id, blocked_id)
);
CREATE INDEX blocks_blocked_id_idx ON blocks (blocked_id);

-- +goose Down
DROP TABLE blocks;
ALTER TABLE tweets DROP COLUMN mention_ranges, DROP COLUMN mention_user_ids;
