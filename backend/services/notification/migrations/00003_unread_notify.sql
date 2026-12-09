-- +goose Up
-- 未讀數可能改變時發出 NOTIFY（payload 為使用者 ID），WatchUnreadNotificationCount 據此重新計算。
-- NOTIFY 在交易提交時才送出，同一交易中相同 payload 只送一次（批次刪除不會洪水）。
-- +goose StatementBegin
CREATE FUNCTION notify_unread() RETURNS trigger AS $$
DECLARE
    uid BIGINT;
BEGIN
    IF TG_TABLE_NAME = 'notifications' THEN
        uid := COALESCE(NEW.recipient_id, OLD.recipient_id);
    ELSE
        uid := COALESCE(NEW.user_id, OLD.user_id);
    END IF;
    PERFORM pg_notify('notification_unread', uid::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER notifications_notify_unread AFTER INSERT OR DELETE ON notifications
    FOR EACH ROW EXECUTE FUNCTION notify_unread();
CREATE TRIGGER read_state_notify_unread AFTER INSERT OR UPDATE ON read_state
    FOR EACH ROW EXECUTE FUNCTION notify_unread();
CREATE TRIGGER hidden_actors_notify_unread AFTER INSERT OR DELETE ON hidden_actors
    FOR EACH ROW EXECUTE FUNCTION notify_unread();

-- +goose Down
DROP TRIGGER hidden_actors_notify_unread ON hidden_actors;
DROP TRIGGER read_state_notify_unread ON read_state;
DROP TRIGGER notifications_notify_unread ON notifications;
DROP FUNCTION notify_unread();
