-- +goose Up
CREATE TABLE notifications (
    id              BIGINT      PRIMARY KEY,           -- 產生此通知的事件 ID（Snowflake：時間排序、重送時冪等）
    recipient_id    BIGINT      NOT NULL,
    type            SMALLINT    NOT NULL,              -- twitterlike.notification.v1.NotificationType
    actor_id        BIGINT      NOT NULL,
    tweet_id        BIGINT      NOT NULL DEFAULT 0,    -- 顯示的貼文：按讚／轉推的對象、回覆本身；追蹤為 0
    source_tweet_id BIGINT      NOT NULL DEFAULT 0,    -- 產生通知的貼文（轉推列、回覆）；刪除時用來移除通知
    created_at      TIMESTAMPTZ NOT NULL
);

-- 同一人對同一則貼文的同類行為只通知一次（重複按讚、取消後再按）。
CREATE UNIQUE INDEX notifications_dedupe_uniq ON notifications (recipient_id, type, actor_id, tweet_id);
CREATE INDEX notifications_recipient_id_id_idx ON notifications (recipient_id, id DESC);
CREATE INDEX notifications_actor_id_idx ON notifications (actor_id);
CREATE INDEX notifications_tweet_id_idx ON notifications (tweet_id) WHERE tweet_id <> 0;
CREATE INDEX notifications_source_tweet_id_idx ON notifications (source_tweet_id) WHERE source_tweet_id <> 0;

-- id <= last_read_id 的通知為已讀。
CREATE TABLE read_state (
    user_id      BIGINT PRIMARY KEY,
    last_read_id BIGINT NOT NULL
);

-- libs/tombstone：已刪除的使用者不再產生或收到通知（處理晚到的事件）。
CREATE TABLE deleted_users (
    user_id    BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_users;
DROP TABLE read_state;
DROP TABLE notifications;
