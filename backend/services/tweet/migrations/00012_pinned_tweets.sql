-- +goose Up
-- 每人最多釘選一則自己的貼文；貼文刪除時釘選隨之取消。
CREATE TABLE pinned_tweets (
    user_id  BIGINT PRIMARY KEY,
    tweet_id BIGINT NOT NULL UNIQUE REFERENCES tweets (id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE pinned_tweets;
