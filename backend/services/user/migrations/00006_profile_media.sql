-- +goose Up
-- 目前使用的頭像、封面媒體（SetAvatar／SetBanner 設定的；註冊時帶入的外部頭像網址為 NULL）。
-- 換掉或移除時以 outbox 發出 ProfileMediaReleased，由 media 服務刪除檔案。
ALTER TABLE profiles ADD COLUMN avatar_media_id BIGINT, ADD COLUMN banner_media_id BIGINT;

-- 既有資料從網址還原媒體 ID（media 服務的公開檔為 avatars/<id>.jpg、banners/<id>.jpg）。
UPDATE profiles SET avatar_media_id = substring(avatar_url from '/avatars/([0-9]+)\.jpg$')::BIGINT
WHERE avatar_url ~ '/avatars/[0-9]+\.jpg$';
UPDATE profiles SET banner_media_id = substring(banner_url from '/banners/([0-9]+)\.jpg$')::BIGINT
WHERE banner_url ~ '/banners/[0-9]+\.jpg$';

-- 已換掉的媒體：檔案會被刪除，不可再設定回來。
CREATE TABLE released_media (
    media_id BIGINT PRIMARY KEY,
    user_id  BIGINT NOT NULL
);

CREATE INDEX released_media_user_id_idx ON released_media (user_id);

-- libs/outbox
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
DROP TABLE released_media;
ALTER TABLE profiles DROP COLUMN banner_media_id, DROP COLUMN avatar_media_id;
