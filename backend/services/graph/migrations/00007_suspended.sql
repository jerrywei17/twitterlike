-- +goose Up
-- auth 的 AccountSuspended／AccountUnsuspended 的副本：停權的帳號不出現在追蹤清單、追蹤請求與推薦中。
CREATE TABLE suspended_users (
    user_id BIGINT PRIMARY KEY
);

-- +goose Down
DROP TABLE suspended_users;
