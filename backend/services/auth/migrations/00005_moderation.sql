-- +goose Up
-- 管理者（由維運以 authctl 指定）與停權。
ALTER TABLE credentials
    ADD COLUMN is_admin     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN suspended_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE credentials DROP COLUMN suspended_at, DROP COLUMN is_admin;
