-- +goose Up
ALTER TABLE profiles
    ADD COLUMN location   TEXT NOT NULL DEFAULT '',
    ADD COLUMN website    TEXT NOT NULL DEFAULT '',
    ADD COLUMN banner_url TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE profiles DROP COLUMN banner_url, DROP COLUMN website, DROP COLUMN location;
