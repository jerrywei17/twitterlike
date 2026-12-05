-- +goose Up
-- 稽核紀錄依帳號篩選。
CREATE INDEX actions_user_id_id_idx ON actions (user_id, id DESC);

-- +goose Down
DROP INDEX actions_user_id_id_idx;
