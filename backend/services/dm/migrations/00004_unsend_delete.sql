-- +goose Up
-- 收回（對雙方）：保留一列顯示「已收回」，文字與圖片刪除。
ALTER TABLE messages ADD COLUMN unsent_at TIMESTAMPTZ;

-- 刪除對話（只對自己）：此 ID（含）之前的訊息自己看不到；對話在有更新的訊息前不出現在列表。
-- changed_at：收回（兩位參與者）或自己刪除訊息、對話時更新，觸發 NOTIFY（WatchInbox 的 change_version）。
ALTER TABLE participants
    ADD COLUMN cleared_message_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN changed_at TIMESTAMPTZ;

-- 刪除單則訊息（只對自己）。
CREATE TABLE hidden_messages (
    user_id    BIGINT NOT NULL,
    user_low   BIGINT NOT NULL,
    user_high  BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    PRIMARY KEY (user_id, message_id),
    FOREIGN KEY (user_low, user_high, message_id) REFERENCES messages (user_low, user_high, id) ON DELETE CASCADE
);
CREATE INDEX hidden_messages_message_idx ON hidden_messages (user_low, user_high, message_id);

-- +goose Down
DROP TABLE hidden_messages;
ALTER TABLE participants DROP COLUMN changed_at, DROP COLUMN cleared_message_id;
ALTER TABLE messages DROP COLUMN unsent_at;
