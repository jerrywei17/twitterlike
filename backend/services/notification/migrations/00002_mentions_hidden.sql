-- +goose Up
-- 一個事件可能產生多則通知（@提及多人）：通知 ID 只需在同一收件者內唯一。
ALTER TABLE notifications DROP CONSTRAINT notifications_pkey;
ALTER TABLE notifications ADD PRIMARY KEY (recipient_id, id);
DROP INDEX notifications_recipient_id_id_idx;

-- user_id 不應看到 actor_id 造成的通知（graph 封鎖／靜音事件的副本）。
-- reason：1 user 封鎖 actor、2 actor 封鎖 user、3 user 靜音 actor。各自獨立，解除其中一種不影響其他。
CREATE TABLE hidden_actors (
    user_id  BIGINT   NOT NULL,
    actor_id BIGINT   NOT NULL,
    reason   SMALLINT NOT NULL,
    PRIMARY KEY (user_id, actor_id, reason)
);
CREATE INDEX hidden_actors_actor_id_idx ON hidden_actors (actor_id);

-- +goose Down
DROP TABLE hidden_actors;
CREATE INDEX notifications_recipient_id_id_idx ON notifications (recipient_id, id DESC);
ALTER TABLE notifications DROP CONSTRAINT notifications_pkey;
ALTER TABLE notifications ADD PRIMARY KEY (id);
