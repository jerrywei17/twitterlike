-- +goose Up
-- 第三方登入的帳號可能沒有密碼。
ALTER TABLE credentials ALTER COLUMN password_hash DROP NOT NULL;
-- email 是否經過驗證（第三方已驗證、或日後的 email 驗證流程）。
-- 只有已驗證的 email 才允許第三方登入自動合併帳號。
ALTER TABLE credentials ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT false;

-- 第三方身分（google、之後的 apple…）。以 provider 的 subject 識別，不以 email 識別（email 可能變更）。
CREATE TABLE identities (
    provider   TEXT        NOT NULL,
    subject    TEXT        NOT NULL,
    user_id    BIGINT      NOT NULL REFERENCES credentials (user_id),
    email      TEXT        NOT NULL,                -- 綁定當時 provider 提供的 email（參考用）
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (provider, subject),
    UNIQUE (user_id, provider)                       -- 每個帳號每個 provider 只綁一個
);

-- +goose Down
DROP TABLE identities;
ALTER TABLE credentials DROP COLUMN email_verified;
UPDATE credentials SET password_hash = '' WHERE password_hash IS NULL;
ALTER TABLE credentials ALTER COLUMN password_hash SET NOT NULL;
