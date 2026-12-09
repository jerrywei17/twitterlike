-- +goose Up
-- 影片與 GIF（purpose 3、4）：背景轉檔。state 3 PROCESSING、4 FAILED。
ALTER TABLE media
    ADD COLUMN duration_ms   INT  NOT NULL DEFAULT 0,
    ADD COLUMN failure       TEXT NOT NULL DEFAULT '',
    ADD COLUMN processing_at TIMESTAMPTZ;

-- 清除：未完成（含轉檔中、失敗）的上傳，以及沒有用在貼文上的貼文媒體
DROP INDEX media_pending_idx;
CREATE INDEX media_unfinished_idx ON media (created_at) WHERE state <> 2;
DROP INDEX media_unattached_idx;
CREATE INDEX media_unattached_idx ON media (created_at) WHERE purpose IN (2, 3, 4) AND tweet_id IS NULL;

-- +goose Down
DROP INDEX media_unattached_idx;
CREATE INDEX media_unattached_idx ON media (created_at) WHERE purpose = 2 AND tweet_id IS NULL;
DROP INDEX media_unfinished_idx;
CREATE INDEX media_pending_idx ON media (created_at) WHERE state = 1;
ALTER TABLE media DROP COLUMN processing_at, DROP COLUMN failure, DROP COLUMN duration_ms;
