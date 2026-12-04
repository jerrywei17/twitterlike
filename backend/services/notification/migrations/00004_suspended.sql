-- +goose Up
-- auth 的 AccountSuspended／AccountUnsuspended 的副本：行為者已停權的通知不顯示、不計入未讀（解除停權後恢復）。
CREATE TABLE suspended_users (
    user_id BIGINT PRIMARY KEY
);

-- 停權／解除停權改變了「有他造成的未讀通知」的收件者的未讀數：逐一 NOTIFY（見 00003）。
-- +goose StatementBegin
CREATE FUNCTION notify_unread_of_actor() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('notification_unread', r.recipient_id::TEXT)
    FROM (
        SELECT DISTINCT n.recipient_id FROM notifications n
        LEFT JOIN read_state rs ON rs.user_id = n.recipient_id
        WHERE n.actor_id = COALESCE(NEW.user_id, OLD.user_id) AND n.id > COALESCE(rs.last_read_id, 0)
    ) r;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER suspended_users_notify_unread AFTER INSERT OR DELETE ON suspended_users
    FOR EACH ROW EXECUTE FUNCTION notify_unread_of_actor();

-- +goose Down
DROP TRIGGER suspended_users_notify_unread ON suspended_users;
DROP FUNCTION notify_unread_of_actor();
DROP TABLE suspended_users;
