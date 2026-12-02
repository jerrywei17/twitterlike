-- +goose Up
CREATE TABLE profiles (
    user_id      BIGINT      PRIMARY KEY,           -- 與 auth 的使用者 ID 相同
    handle       TEXT        NOT NULL,              -- 保留使用者輸入的大小寫；唯一性不分大小寫
    display_name TEXT        NOT NULL DEFAULT '',
    bio          TEXT        NOT NULL DEFAULT '',
    avatar_url   TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX profiles_handle_lower_idx ON profiles (lower(handle));

-- libs/inbox：已處理的事件（去重）
CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL,
    event_id     BIGINT      NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);

-- +goose Down
DROP TABLE processed_events;
DROP TABLE profiles;
