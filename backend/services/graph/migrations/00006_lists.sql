-- +goose Up
-- 使用者自訂的列表。成員數由 list_members 計算（每個列表最多 100 人）。
CREATE TABLE lists (
    id          BIGINT      PRIMARY KEY,
    owner_id    BIGINT      NOT NULL,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    private     BOOLEAN     NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX lists_owner_idx ON lists (owner_id, id DESC);

CREATE TABLE list_members (
    list_id    BIGINT      NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL,
    -- Snowflake：成員清單依加入順序分頁
    id         BIGINT      NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (list_id, user_id)
);
CREATE INDEX list_members_list_idx ON list_members (list_id, id DESC);
CREATE INDEX list_members_user_idx ON list_members (user_id);

-- +goose Down
DROP TABLE list_members;
DROP TABLE lists;
