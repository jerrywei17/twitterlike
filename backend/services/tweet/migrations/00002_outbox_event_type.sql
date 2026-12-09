-- +goose Up
-- libs/outbox 以 event_type 填 Kafka header，讓消費端知道如何解碼 payload。
ALTER TABLE outbox ADD COLUMN event_type TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ALTER COLUMN event_type DROP DEFAULT;

-- +goose Down
ALTER TABLE outbox DROP COLUMN event_type;
