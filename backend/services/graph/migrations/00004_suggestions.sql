-- +goose Up
-- 推薦追蹤：依追蹤者數取熱門帳號。
CREATE INDEX user_counts_followers_count_idx ON user_counts (followers_count DESC, user_id) WHERE followers_count > 0;

-- +goose Down
DROP INDEX user_counts_followers_count_idx;
