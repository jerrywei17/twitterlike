-- +goose Up
-- 一對一對話：每對使用者一個，以 (user_low, user_high) 識別（user_low < user_high）。
CREATE TABLE messages (
    user_low   BIGINT      NOT NULL,
    user_high  BIGINT      NOT NULL,
    id         BIGINT      NOT NULL,              -- Snowflake：時間排序、分頁游標
    sender_id  BIGINT      NOT NULL,
    text       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_low, user_high, id),
    CHECK (user_low < user_high),
    CHECK (sender_id = user_low OR sender_id = user_high)
);
CREATE INDEX messages_user_high_idx ON messages (user_high); -- 刪除帳號時找出他的訊息

-- 每個對話的兩位參與者各一列：收件匣排序與已讀位置。
CREATE TABLE participants (
    user_id              BIGINT      NOT NULL,
    peer_id              BIGINT      NOT NULL,
    last_message_id      BIGINT      NOT NULL,
    last_read_message_id BIGINT      NOT NULL DEFAULT 0,
    read_at              TIMESTAMPTZ,          -- 最後一次已讀位置前進的時間（對方的 read_version）；NULL 表示沒讀過
    PRIMARY KEY (user_id, peer_id),
    CHECK (user_id <> peer_id)
);
CREATE INDEX participants_inbox_idx ON participants (user_id, last_message_id DESC);
CREATE INDEX participants_peer_id_idx ON participants (peer_id);

-- 收件匣可能改變時通知兩位參與者（payload 為使用者 ID），WatchInbox 據此重新計算。
-- NOTIFY 在交易提交時才送出，同一交易中相同 payload 只送一次。
-- +goose StatementBegin
CREATE FUNCTION notify_inbox() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('dm_inbox', COALESCE(NEW.user_id, OLD.user_id)::TEXT);
    PERFORM pg_notify('dm_inbox', COALESCE(NEW.peer_id, OLD.peer_id)::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER participants_notify_inbox AFTER INSERT OR UPDATE OR DELETE ON participants
    FOR EACH ROW EXECUTE FUNCTION notify_inbox();

-- libs/tombstone：已刪除的使用者，拒絕寄給他或由他寄出的訊息。
CREATE TABLE deleted_users (
    user_id    BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_users;
DROP TRIGGER participants_notify_inbox ON participants;
DROP FUNCTION notify_inbox();
DROP TABLE participants;
DROP TABLE messages;
