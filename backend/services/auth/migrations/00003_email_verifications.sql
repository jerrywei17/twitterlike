-- +goose Up
-- 每個帳號同時只有一組有效的驗證碼（重寄即覆蓋）。
CREATE TABLE email_verifications (
    user_id    BIGINT      PRIMARY KEY REFERENCES credentials (user_id),
    email      TEXT        NOT NULL,                -- 驗證碼寄送的 email；帳號 email 若已變更則此碼失效
    code_hash  BYTEA       NOT NULL,                -- SHA-256，不存明文
    attempts   INT         NOT NULL DEFAULT 0,
    sent_at    TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE email_verifications;
