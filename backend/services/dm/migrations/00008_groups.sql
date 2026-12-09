-- +goose Up
-- 群組對話（3–50 人）。訊息 ID 與一對一訊息來自同一個產生器，所以兩種對話可以用最新訊息 ID 一起排序、分頁。
CREATE TABLE groups (
    id              BIGINT      PRIMARY KEY,
    name            TEXT        NOT NULL DEFAULT '',
    last_message_id BIGINT      NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL
);

-- 成員。joined_message_id 是加入時的系統訊息：只看得到 id >= 它的訊息。退出、被移除時刪除這一列。
CREATE TABLE group_members (
    group_id             BIGINT      NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id              BIGINT      NOT NULL,
    is_admin             BOOLEAN     NOT NULL DEFAULT false,
    joined_message_id    BIGINT      NOT NULL,
    joined_at            TIMESTAMPTZ NOT NULL,
    last_read_message_id BIGINT      NOT NULL DEFAULT 0,
    read_at              TIMESTAMPTZ,
    cleared_message_id   BIGINT      NOT NULL DEFAULT 0,  -- 刪除對話（只對自己）
    changed_at           TIMESTAMPTZ,                     -- 自己刪除訊息、對話時更新（WatchInbox 的 change_version）
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_user_idx ON group_members (user_id);

-- 訊息。kind 0 是一般訊息；其他是系統訊息（GroupEventType），sender_id 是做這件事的人（0 表示系統），
-- target_ids 是對象，text 是改名後的名稱。
CREATE TABLE group_messages (
    group_id   BIGINT      NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    id         BIGINT      NOT NULL,
    sender_id  BIGINT      NOT NULL,
    kind       SMALLINT    NOT NULL DEFAULT 0,
    target_ids BIGINT[]    NOT NULL DEFAULT '{}',
    text       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    unsent_at  TIMESTAMPTZ,
    PRIMARY KEY (group_id, id)
);
CREATE INDEX group_messages_sender_idx ON group_messages (sender_id); -- 刪除帳號時

CREATE TABLE group_message_media (
    group_id   BIGINT   NOT NULL,
    message_id BIGINT   NOT NULL,
    position   SMALLINT NOT NULL,
    media_id   BIGINT   NOT NULL UNIQUE,
    alt_text   TEXT     NOT NULL DEFAULT '',
    width      INT      NOT NULL,
    height     INT      NOT NULL,
    PRIMARY KEY (message_id, position),
    FOREIGN KEY (group_id, message_id) REFERENCES group_messages (group_id, id) ON DELETE CASCADE
);
CREATE INDEX group_message_media_message_idx ON group_message_media (group_id, message_id);

-- 使用者離開群組（退出、被移除）的時間：成員那一列已刪除，改記在這裡（WatchInbox 的 change_version）。
CREATE TABLE inbox_changes (
    user_id    BIGINT      PRIMARY KEY,
    changed_at TIMESTAMPTZ NOT NULL
);

-- 一個媒體只能用在一則訊息（一對一或群組）：兩種訊息在傳送時都先寫入這裡。
CREATE TABLE media_uses (
    media_id BIGINT PRIMARY KEY
);
INSERT INTO media_uses (media_id) SELECT media_id FROM message_media;

-- 成員自己的列改變時通知他（加入、退出、已讀、刪除）。其他成員的通知在交易中明確送出（NotifyGroupMembers）。
-- +goose StatementBegin
CREATE FUNCTION notify_group_member() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('dm_inbox', COALESCE(NEW.user_id, OLD.user_id)::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER group_members_notify_inbox AFTER INSERT OR UPDATE OR DELETE ON group_members
    FOR EACH ROW EXECUTE FUNCTION notify_group_member();

-- +goose Down
DROP TABLE inbox_changes;
DROP TRIGGER group_members_notify_inbox ON group_members;
DROP FUNCTION notify_group_member();
DROP TABLE media_uses;
DROP TABLE group_message_media;
DROP TABLE group_messages;
DROP TABLE group_members;
DROP TABLE groups;
