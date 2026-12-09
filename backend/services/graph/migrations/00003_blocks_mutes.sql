-- +goose Up
CREATE TABLE blocks (
    blocker_id BIGINT      NOT NULL,
    blocked_id BIGINT      NOT NULL,
    id         BIGINT      NOT NULL,  -- Snowflake，列表分頁用
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (blocker_id, blocked_id),
    CHECK (blocker_id <> blocked_id)
);
CREATE INDEX blocks_blocker_id_id_idx ON blocks (blocker_id, id DESC);
CREATE INDEX blocks_blocked_id_idx ON blocks (blocked_id);

CREATE TABLE mutes (
    muter_id   BIGINT      NOT NULL,
    muted_id   BIGINT      NOT NULL,
    id         BIGINT      NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (muter_id, muted_id),
    CHECK (muter_id <> muted_id)
);
CREATE INDEX mutes_muter_id_id_idx ON mutes (muter_id, id DESC);
CREATE INDEX mutes_muted_id_idx ON mutes (muted_id);

-- +goose Down
DROP TABLE mutes;
DROP TABLE blocks;
