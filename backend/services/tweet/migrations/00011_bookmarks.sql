-- +goose Up
-- 書籤只有本人看得到：沒有計數、不發事件。貼文刪除時一併刪除。
CREATE TABLE bookmarks (
    tweet_id   BIGINT      NOT NULL REFERENCES tweets (id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL,
    id         BIGINT      NOT NULL,                  -- Snowflake，分頁游標
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, tweet_id)
);

CREATE INDEX bookmarks_user_id_id_idx ON bookmarks (user_id, id DESC);

-- +goose Down
DROP TABLE bookmarks;
