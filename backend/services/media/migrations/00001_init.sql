-- +goose Up
CREATE TABLE media (
    id         BIGINT      PRIMARY KEY,   -- Snowflake ID
    owner_id   BIGINT      NOT NULL,
    purpose    SMALLINT    NOT NULL,      -- media.v1.MediaPurpose
    state      SMALLINT    NOT NULL,      -- media.v1.MediaState：1 PENDING、2 READY
    width      INT         NOT NULL DEFAULT 0,
    height     INT         NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    ready_at   TIMESTAMPTZ
);

CREATE INDEX media_owner_idx ON media (owner_id, id);
-- 清除逾期未完成的上傳
CREATE INDEX media_pending_idx ON media (created_at) WHERE state = 1;

-- libs/tombstone：已刪除的使用者（刪除後拒絕舊 token 的寫入）
CREATE TABLE deleted_users (
    user_id    BIGINT      PRIMARY KEY,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE deleted_users;
DROP TABLE media;
