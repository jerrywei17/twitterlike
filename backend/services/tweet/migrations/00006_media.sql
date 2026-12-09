-- +goose Up
-- 貼文附加的圖片（media 服務的副本，發文時寫入）。media_id 為主鍵：同一張圖片只能用在一則貼文。
CREATE TABLE tweet_media (
    media_id BIGINT   PRIMARY KEY,
    tweet_id BIGINT   NOT NULL REFERENCES tweets (id) ON DELETE CASCADE,
    position SMALLINT NOT NULL,
    url      TEXT     NOT NULL,
    width    INT      NOT NULL,
    height   INT      NOT NULL,
    alt_text TEXT     NOT NULL DEFAULT ''
);
CREATE INDEX tweet_media_tweet_idx ON tweet_media (tweet_id, position);

-- +goose Down
DROP TABLE tweet_media;
