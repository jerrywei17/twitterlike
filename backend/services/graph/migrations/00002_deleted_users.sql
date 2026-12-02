-- +goose Up
-- libs/tombstone：已刪除的使用者，拒絕其後續寫入（帳號刪除後尚未過期的 access token）。
CREATE TABLE deleted_users (
    user_id    BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_users;
