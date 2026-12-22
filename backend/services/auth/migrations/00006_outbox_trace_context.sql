-- +goose Up
-- libs/outbox：寫入事件時記下 W3C trace context，relay 送出時放進 Kafka header，讓消費端接續同一條 trace。
ALTER TABLE outbox ADD COLUMN trace_context JSONB;

-- +goose Down
ALTER TABLE outbox DROP COLUMN trace_context;
