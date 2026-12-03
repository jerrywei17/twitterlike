-- +goose Up
-- 受保護的帳號（私人帳號）：追蹤需要核准。
CREATE TABLE protected_users (
    user_id    BIGINT      PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 尚未處理的追蹤請求（requester 想追蹤 target）。
CREATE TABLE follow_requests (
    requester_id BIGINT      NOT NULL,
    target_id    BIGINT      NOT NULL,
    id           BIGINT      NOT NULL,  -- Snowflake：分頁游標
    created_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (requester_id, target_id),
    CHECK (requester_id <> target_id)
);
CREATE INDEX follow_requests_target_idx ON follow_requests (target_id, id DESC);

-- +goose Down
DROP TABLE follow_requests;
DROP TABLE protected_users;
