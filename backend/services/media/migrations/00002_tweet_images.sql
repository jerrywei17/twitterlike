-- +goose Up
-- 貼文圖片所屬的貼文（由 TweetCreated 事件設定）；NULL 表示尚未使用。
ALTER TABLE media ADD COLUMN tweet_id BIGINT;
CREATE INDEX media_tweet_idx ON media (tweet_id) WHERE tweet_id IS NOT NULL;
-- 清除沒有用在貼文上的貼文圖片
CREATE INDEX media_unattached_idx ON media (created_at) WHERE purpose = 2 AND tweet_id IS NULL;

-- +goose Down
DROP INDEX media_unattached_idx;
DROP INDEX media_tweet_idx;
ALTER TABLE media DROP COLUMN tweet_id;
