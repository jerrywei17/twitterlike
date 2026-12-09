-- +goose Up
-- 驗證碼寄送的每日上限：記錄目前 24 小時視窗的起點與寄送次數。
ALTER TABLE email_verifications
    ADD COLUMN window_start TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN window_sends INT         NOT NULL DEFAULT 1;

CREATE TABLE password_resets (
    id         BIGINT      PRIMARY KEY,
    user_id    BIGINT      NOT NULL REFERENCES credentials (user_id),
    token_hash BYTEA       NOT NULL UNIQUE,          -- SHA-256，不存明文
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ                           -- 已使用或已作廢
);

CREATE INDEX password_resets_user_id_created_at_idx ON password_resets (user_id, created_at DESC);
CREATE INDEX password_resets_expires_at_idx ON password_resets (expires_at);

-- 定期刪除逾期未驗證帳號用。
CREATE INDEX credentials_unverified_created_at_idx ON credentials (created_at) WHERE NOT email_verified;

-- +goose Down
DROP INDEX credentials_unverified_created_at_idx;
DROP TABLE password_resets;
ALTER TABLE email_verifications DROP COLUMN window_sends, DROP COLUMN window_start;
