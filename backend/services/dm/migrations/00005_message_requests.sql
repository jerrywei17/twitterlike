-- +goose Up
-- 訊息請求：收件者這一列為 true 時，對話在他的「訊息請求」而不是收件匣；接受、回覆、或傳送時已可直接傳時變成 false（之後不再變回）。
ALTER TABLE participants ADD COLUMN is_request BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX participants_requests_idx ON participants (user_id, last_message_id DESC) WHERE is_request;

-- 私訊設定；沒有列時使用預設值（接受訊息請求）。
CREATE TABLE settings (
    user_id                BIGINT  PRIMARY KEY,
    allow_message_requests BOOLEAN NOT NULL
);

-- +goose Down
DROP TABLE settings;
DROP INDEX participants_requests_idx;
ALTER TABLE participants DROP COLUMN is_request;
