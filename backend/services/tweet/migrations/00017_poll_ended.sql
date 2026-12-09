-- +goose Up
-- 投票結束時發出 PollEnded（見 service.EmitEndedPolls）；ended_event_at 記錄已發出，不重複。
ALTER TABLE polls ADD COLUMN ended_event_at TIMESTAMPTZ;
-- 這個版本之前就已結束的投票不補發。
UPDATE polls SET ended_event_at = now() WHERE ends_at <= now();
CREATE INDEX polls_pending_end_idx ON polls (ends_at) WHERE ended_event_at IS NULL;

-- +goose Down
DROP INDEX polls_pending_end_idx;
ALTER TABLE polls DROP COLUMN ended_event_at;
