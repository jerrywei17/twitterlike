-- +goose Up
-- 訊息附加的圖片（media 服務的 DM_IMAGE），依 position 排序。網址在讀取時向 media 服務取得（有期限的簽章網址）。
CREATE TABLE message_media (
    user_low   BIGINT   NOT NULL,
    user_high  BIGINT   NOT NULL,
    message_id BIGINT   NOT NULL,
    position   SMALLINT NOT NULL,
    media_id   BIGINT   NOT NULL UNIQUE,   -- 一個媒體只能用在一則訊息
    alt_text   TEXT     NOT NULL DEFAULT '',
    width      INT      NOT NULL,
    height     INT      NOT NULL,
    PRIMARY KEY (message_id, position),
    FOREIGN KEY (user_low, user_high, message_id) REFERENCES messages (user_low, user_high, id) ON DELETE CASCADE
);
CREATE INDEX message_media_message_idx ON message_media (user_low, user_high, message_id);

-- Transactional outbox（libs/outbox）：與訊息同交易寫入，由 relay 送進 Kafka（dm.events.v1）。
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
DROP TABLE message_media;
