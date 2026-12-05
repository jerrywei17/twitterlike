-- +goose Up
-- 頭像、封面（purpose 1、5）是否已確認為個人檔案正在使用。
-- 上傳超過保留期仍未確認的，定期向 user 服務查詢：正在使用的標記起來（之後換掉時由 ProfileMediaReleased 刪除），沒有使用的刪除。
ALTER TABLE media ADD COLUMN in_use BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX media_profile_unconfirmed_idx ON media (created_at) WHERE purpose IN (1, 5) AND state = 2 AND NOT in_use;

-- +goose Down
DROP INDEX media_profile_unconfirmed_idx;
ALTER TABLE media DROP COLUMN in_use;
