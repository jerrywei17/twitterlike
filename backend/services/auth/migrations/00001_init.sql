-- +goose Up
CREATE TABLE credentials (
    user_id       BIGINT      PRIMARY KEY,           -- Snowflake ID，全系統的使用者 ID
    email         TEXT        NOT NULL UNIQUE,       -- 已正規化（trim + 小寫）
    password_hash TEXT        NOT NULL,              -- argon2id PHC 字串
    created_at    TIMESTAMPTZ NOT NULL
);

-- 一個 family = 一次登入產生的 refresh token 鏈（每次換發延續同一個 family）。
CREATE TABLE refresh_tokens (
    id          BIGINT      PRIMARY KEY,
    user_id     BIGINT      NOT NULL REFERENCES credentials (user_id),
    family_id   BIGINT      NOT NULL,
    token_hash  BYTEA       NOT NULL UNIQUE,         -- SHA-256(token)，不存明文
    created_at  TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ
);

CREATE INDEX refresh_tokens_family_id_idx ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_expires_at_idx ON refresh_tokens (expires_at);

CREATE TABLE outbox (
    id           BIGINT      PRIMARY KEY,
    topic        TEXT        NOT NULL,
    key          BYTEA       NOT NULL,
    event_type   TEXT        NOT NULL,
    payload      BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox;
DROP TABLE refresh_tokens;
DROP TABLE credentials;
