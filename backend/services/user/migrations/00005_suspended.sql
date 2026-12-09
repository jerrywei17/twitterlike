-- +goose Up
-- auth 的 AccountSuspended／AccountUnsuspended 的副本（顯示用；搜尋略過停權帳號）。
ALTER TABLE profiles ADD COLUMN suspended BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE profiles DROP COLUMN suspended;
