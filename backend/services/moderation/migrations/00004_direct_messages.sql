-- +goose Up
-- 私訊案件：dm_message_id 非 0（tweet_id 為 0），user_id 是傳送者；只保存被檢舉的那一則訊息的文字與圖片數。
ALTER TABLE cases
    ADD COLUMN dm_message_id       BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN message_text        TEXT   NOT NULL DEFAULT '',
    ADD COLUMN message_image_count INT    NOT NULL DEFAULT 0;
DROP INDEX cases_open_target_idx;
CREATE UNIQUE INDEX cases_open_target_idx ON cases (tweet_id, dm_message_id, user_id) WHERE status = 1;

ALTER TABLE actions ADD COLUMN dm_message_id BIGINT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE actions DROP COLUMN dm_message_id;
DROP INDEX cases_open_target_idx;
DELETE FROM cases WHERE dm_message_id <> 0;
CREATE UNIQUE INDEX cases_open_target_idx ON cases (tweet_id, user_id) WHERE status = 1;
ALTER TABLE cases DROP COLUMN message_image_count, DROP COLUMN message_text, DROP COLUMN dm_message_id;
