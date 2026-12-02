-- +goose Up
-- 由 auth 事件維護的使用者清單（判斷追蹤對象是否存在）。
CREATE TABLE known_users (
    user_id BIGINT PRIMARY KEY
);

CREATE TABLE follows (
    follower_id BIGINT      NOT NULL,
    followee_id BIGINT      NOT NULL,
    id          BIGINT      NOT NULL,                 -- Snowflake，分頁游標（依時間排序）
    created_at  TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (follower_id, followee_id),
    CHECK (follower_id <> followee_id)
);

CREATE INDEX follows_followee_id_id_idx ON follows (followee_id, id DESC); -- 某人的追蹤者
CREATE INDEX follows_follower_id_id_idx ON follows (follower_id, id DESC); -- 某人追蹤的人

-- 與 follows 在同一交易中維護。
CREATE TABLE user_counts (
    user_id         BIGINT PRIMARY KEY,
    followers_count BIGINT NOT NULL DEFAULT 0 CHECK (followers_count >= 0),
    following_count BIGINT NOT NULL DEFAULT 0 CHECK (following_count >= 0)
);

CREATE TABLE outbox (
    id           BIGINT      PRIMARY KEY,
    topic        TEXT        NOT NULL,
    key          BYTEA       NOT NULL,
    event_type   TEXT        NOT NULL,
    payload      BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL,
    event_id     BIGINT      NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);

-- +goose Down
DROP TABLE processed_events;
DROP TABLE outbox;
DROP TABLE user_counts;
DROP TABLE follows;
DROP TABLE known_users;
