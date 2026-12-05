-- +goose Up
-- graph 的靜音關係副本（UserMuted／UserUnmuted）：user_id 靜音 muted_id。
-- 靜音的人仍可傳訊息，但對話不計入未讀對話數與訊息請求數。
CREATE TABLE muted (
    user_id  BIGINT NOT NULL,
    muted_id BIGINT NOT NULL,
    PRIMARY KEY (user_id, muted_id)
);
CREATE INDEX muted_muted_idx ON muted (muted_id); -- 刪除帳號時

-- +goose Down
DROP TABLE muted;
