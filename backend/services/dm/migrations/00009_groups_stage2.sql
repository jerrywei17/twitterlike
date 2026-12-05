-- +goose Up
-- 刪除群組中的單則訊息（只對自己）。
CREATE TABLE group_hidden_messages (
    user_id    BIGINT NOT NULL,
    group_id   BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    PRIMARY KEY (user_id, message_id),
    FOREIGN KEY (group_id, message_id) REFERENCES group_messages (group_id, id) ON DELETE CASCADE
);
CREATE INDEX group_hidden_messages_message_idx ON group_hidden_messages (group_id, message_id);

-- 群組的「正在輸入…」：同 typing，其他成員看得到。通知在交易中明確送出（NotifyGroupMembers）。
CREATE UNLOGGED TABLE group_typing (
    group_id   BIGINT      NOT NULL,
    user_id    BIGINT      NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_typing_user_idx ON group_typing (user_id);

-- +goose Down
DROP TABLE group_typing;
DROP TABLE group_hidden_messages;
