-- +goose Up
-- 引用轉推：引用是一則一般貼文，quoted_tweet_id 指向被引用的原文（原文刪除後仍保留）。
ALTER TABLE tweets
    ADD COLUMN quoted_tweet_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN quote_count     BIGINT NOT NULL DEFAULT 0 CHECK (quote_count >= 0);
CREATE INDEX tweets_quoted_tweet_id_idx ON tweets (quoted_tweet_id, id) WHERE quoted_tweet_id <> 0;

-- +goose Down
DROP INDEX tweets_quoted_tweet_id_idx;
ALTER TABLE tweets DROP COLUMN quote_count, DROP COLUMN quoted_tweet_id;
