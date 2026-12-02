-- +goose Up
-- 轉推是一則貼文（text 為空），指向原文；每人對同一則原文最多一則轉推。
ALTER TABLE tweets
    ADD COLUMN retweet_of_tweet_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN retweet_of_user_id  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN like_count          BIGINT NOT NULL DEFAULT 0 CHECK (like_count >= 0),
    ADD COLUMN retweet_count       BIGINT NOT NULL DEFAULT 0 CHECK (retweet_count >= 0);

CREATE UNIQUE INDEX tweets_author_id_retweet_of_uniq ON tweets (author_id, retweet_of_tweet_id) WHERE retweet_of_tweet_id <> 0;
CREATE INDEX tweets_retweet_of_tweet_id_id_idx ON tweets (retweet_of_tweet_id, id DESC) WHERE retweet_of_tweet_id <> 0;
CREATE INDEX tweets_retweet_of_user_id_idx ON tweets (retweet_of_user_id) WHERE retweet_of_tweet_id <> 0;

-- 貼文刪除時一併刪除其按讚。
CREATE TABLE likes (
    tweet_id   BIGINT      NOT NULL REFERENCES tweets (id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL,
    id         BIGINT      NOT NULL,                  -- Snowflake，分頁游標
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tweet_id, user_id)
);

CREATE INDEX likes_tweet_id_id_idx ON likes (tweet_id, id DESC); -- 某則貼文的按讚者
CREATE INDEX likes_user_id_id_idx ON likes (user_id, id DESC);   -- 某人按讚過的貼文

-- libs/tombstone：已刪除的使用者，拒絕其後續寫入。
CREATE TABLE deleted_users (
    user_id    BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_users;
DROP TABLE likes;
DROP INDEX tweets_retweet_of_user_id_idx;
DROP INDEX tweets_retweet_of_tweet_id_id_idx;
DROP INDEX tweets_author_id_retweet_of_uniq;
ALTER TABLE tweets
    DROP COLUMN retweet_count,
    DROP COLUMN like_count,
    DROP COLUMN retweet_of_user_id,
    DROP COLUMN retweet_of_tweet_id;
