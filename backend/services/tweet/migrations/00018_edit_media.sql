-- +goose Up
-- 編輯貼文可修改媒體。版本 v（0 為原始版本，第 k 次編輯後為 k）的媒體：added_in <= v 且 (removed_in IS NULL 或 removed_in > v)。
-- 目前的媒體：removed_in IS NULL。移除的媒體保留（編輯紀錄），貼文刪除時才一併刪除。
ALTER TABLE tweet_media
    ADD COLUMN added_in   SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN removed_in SMALLINT;

-- +goose Down
DELETE FROM tweet_media WHERE removed_in IS NOT NULL;
ALTER TABLE tweet_media DROP COLUMN removed_in, DROP COLUMN added_in;
