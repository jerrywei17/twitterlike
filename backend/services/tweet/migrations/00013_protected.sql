-- +goose Up
-- graph 的 UserProtectionChanged 的副本：受保護的帳號（只有追蹤者看得到貼文）。
-- 讀取時遇到其中的作者，才向 graph 確認讀者是否追蹤。
CREATE TABLE protected_users (
    user_id BIGINT PRIMARY KEY
);

-- +goose Down
DROP TABLE protected_users;
