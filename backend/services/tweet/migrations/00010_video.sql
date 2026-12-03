-- +goose Up
-- 影片與 GIF：kind 對應 tweet.v1.MediaType（1 圖片、2 影片、3 GIF），封面與長度。
ALTER TABLE tweet_media
    ADD COLUMN kind        SMALLINT NOT NULL DEFAULT 1,
    ADD COLUMN poster_url  TEXT     NOT NULL DEFAULT '',
    ADD COLUMN duration_ms INT      NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE tweet_media DROP COLUMN duration_ms, DROP COLUMN poster_url, DROP COLUMN kind;
