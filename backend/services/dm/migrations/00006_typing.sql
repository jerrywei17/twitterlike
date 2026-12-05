-- +goose Up
-- 「正在輸入…」：user_id 正在輸入要給 peer_id 的訊息，到 expires_at 為止。短暫的狀態，不需要持久：UNLOGGED（不寫 WAL，當機後清空）。
-- 傳送訊息、明確停止時刪除；過期的列在同一人下次更新時清除。
CREATE UNLOGGED TABLE typing (
    user_id    BIGINT      NOT NULL,
    peer_id    BIGINT      NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, peer_id)
);
CREATE INDEX typing_peer_idx ON typing (peer_id);

-- 通知接收的一方（WatchInbox 重新計算）。
-- +goose StatementBegin
CREATE FUNCTION notify_typing() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('dm_inbox', COALESCE(NEW.peer_id, OLD.peer_id)::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER typing_notify AFTER INSERT OR UPDATE OR DELETE ON typing
    FOR EACH ROW EXECUTE FUNCTION notify_typing();

-- +goose Down
DROP TRIGGER typing_notify ON typing;
DROP FUNCTION notify_typing();
DROP TABLE typing;
