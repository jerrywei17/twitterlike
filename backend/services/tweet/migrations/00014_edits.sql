-- +goose Up
-- 編輯貼文：目前的內容留在 tweets，之前的版本存到 tweet_edits（seq 0 是原始版本）。
ALTER TABLE tweets
    ADD COLUMN edit_count SMALLINT    NOT NULL DEFAULT 0,
    ADD COLUMN edited_at  TIMESTAMPTZ;

CREATE TABLE tweet_edits (
    tweet_id   BIGINT      NOT NULL REFERENCES tweets (id) ON DELETE CASCADE,
    seq        SMALLINT    NOT NULL,
    text       TEXT        NOT NULL,
    -- 這個版本出現的時間
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tweet_id, seq)
);

-- +goose Down
DROP TABLE tweet_edits;
ALTER TABLE tweets DROP COLUMN edited_at, DROP COLUMN edit_count;
