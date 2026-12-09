-- +goose Up
-- 投票：貼文附加的選項與票數；poll_votes 記錄誰投了哪個（每人一票）。
CREATE TABLE polls (
    tweet_id BIGINT      PRIMARY KEY REFERENCES tweets (id) ON DELETE CASCADE,
    ends_at  TIMESTAMPTZ NOT NULL
);

CREATE TABLE poll_options (
    tweet_id   BIGINT   NOT NULL REFERENCES polls (tweet_id) ON DELETE CASCADE,
    -- 從 1 開始
    position   SMALLINT NOT NULL,
    label      TEXT     NOT NULL,
    vote_count BIGINT   NOT NULL DEFAULT 0,
    PRIMARY KEY (tweet_id, position)
);

CREATE TABLE poll_votes (
    tweet_id   BIGINT      NOT NULL REFERENCES polls (tweet_id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL,
    position   SMALLINT    NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tweet_id, user_id)
);
CREATE INDEX poll_votes_user_idx ON poll_votes (user_id);

-- +goose Down
DROP TABLE poll_votes;
DROP TABLE poll_options;
DROP TABLE polls;
