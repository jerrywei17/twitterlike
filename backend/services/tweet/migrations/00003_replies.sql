-- +goose Up
-- 回覆欄位以 0 表示「不是回覆」（與 API 一致）；不設外鍵，因為被回覆的貼文可以刪除。
ALTER TABLE tweets
    ADD COLUMN in_reply_to_tweet_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN in_reply_to_user_id  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN conversation_id      BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN reply_count          BIGINT NOT NULL DEFAULT 0 CHECK (reply_count >= 0);

UPDATE tweets SET conversation_id = id;
ALTER TABLE tweets ALTER COLUMN conversation_id DROP DEFAULT;

-- 某則貼文的回覆
CREATE INDEX tweets_in_reply_to_tweet_id_id_idx ON tweets (in_reply_to_tweet_id, id) WHERE in_reply_to_tweet_id <> 0;
-- 個人頁面「貼文」分頁（不含回覆）；含回覆時用既有的 (author_id, id DESC)
CREATE INDEX tweets_author_id_id_posts_idx ON tweets (author_id, id DESC) WHERE in_reply_to_tweet_id = 0;

-- +goose Down
DROP INDEX tweets_author_id_id_posts_idx;
DROP INDEX tweets_in_reply_to_tweet_id_id_idx;
ALTER TABLE tweets
    DROP COLUMN reply_count,
    DROP COLUMN conversation_id,
    DROP COLUMN in_reply_to_user_id,
    DROP COLUMN in_reply_to_tweet_id;
