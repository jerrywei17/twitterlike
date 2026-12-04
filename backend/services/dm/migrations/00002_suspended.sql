-- +goose Up
-- auth 的 AccountSuspended／AccountUnsuspended 的副本：對方已停權的對話不出現在列表與未讀數中，也不能再傳訊息給他。
CREATE TABLE suspended_users (
    user_id BIGINT PRIMARY KEY
);

-- +goose Down
DROP TABLE suspended_users;
