-- +goose Up
-- auth 的 AccountSuspended／AccountUnsuspended 的副本：停權帳號的貼文對所有人隱藏。
CREATE TABLE suspended_users (
    user_id BIGINT PRIMARY KEY
);

-- +goose Down
DROP TABLE suspended_users;
