-- +goose Up
-- 檢舉結果通知：被檢舉的是私訊（不保存訊息文字）。
ALTER TABLE notifications ADD COLUMN about_direct_message BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE notifications DROP COLUMN about_direct_message;
