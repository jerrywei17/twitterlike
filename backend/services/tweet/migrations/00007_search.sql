-- +goose Up
-- 搜尋貼文：text 的部分比對（ILIKE '%…%'）。pg_trgm 是 trusted extension，資料庫擁有者即可建立。
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX tweets_text_trgm_idx ON tweets USING gin (text gin_trgm_ops) WHERE retweet_of_tweet_id = 0;

-- +goose Down
DROP INDEX tweets_text_trgm_idx;
