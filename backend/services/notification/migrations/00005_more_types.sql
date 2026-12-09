-- +goose Up
-- 追蹤請求、列表、投票結束、檢舉結果的通知。
-- subject_id：LIST_MEMBER_ADDED 為列表 ID、REPORT_RESOLVED／MODERATION_ACTION 為案件 ID，其他為 0。
-- moderation_action、about_tweet、text：REPORT_RESOLVED／MODERATION_ACTION 的內容（text 為被檢舉貼文當時的文字）。
-- 這兩種通知沒有行為者（actor_id = 0）。
ALTER TABLE notifications
    ADD COLUMN subject_id        BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN moderation_action SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN about_tweet       BOOLEAN  NOT NULL DEFAULT false,
    ADD COLUMN text              TEXT     NOT NULL DEFAULT '';

-- 同一案件、同一列表的通知只出現一次（例如分批事件重複告知被檢舉者、投票作者）。
DROP INDEX notifications_dedupe_uniq;
CREATE UNIQUE INDEX notifications_dedupe_uniq ON notifications (recipient_id, type, actor_id, tweet_id, subject_id);
CREATE INDEX notifications_type_subject_id_idx ON notifications (type, subject_id) WHERE subject_id <> 0;

-- +goose Down
DROP INDEX notifications_type_subject_id_idx;
DELETE FROM notifications WHERE subject_id <> 0;
DROP INDEX notifications_dedupe_uniq;
CREATE UNIQUE INDEX notifications_dedupe_uniq ON notifications (recipient_id, type, actor_id, tweet_id);
ALTER TABLE notifications
    DROP COLUMN text,
    DROP COLUMN about_tweet,
    DROP COLUMN moderation_action,
    DROP COLUMN subject_id;
