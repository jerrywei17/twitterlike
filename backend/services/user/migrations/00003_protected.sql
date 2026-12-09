-- +goose Up
-- graph 的 UserProtectionChanged 的副本（顯示用；是否能看貼文由 graph／tweet 判斷）。
ALTER TABLE profiles ADD COLUMN protected BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE profiles DROP COLUMN protected;
