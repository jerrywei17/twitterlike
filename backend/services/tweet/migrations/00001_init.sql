-- +goose Up
CREATE TABLE tweets (
    id         BIGINT      PRIMARY KEY,               -- Snowflake ID
    author_id  BIGINT      NOT NULL,
    text       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX tweets_author_id_id_idx ON tweets (author_id, id DESC);

-- Transactional outbox：與業務資料同交易寫入，由 relay 送進 Kafka。
CREATE TABLE outbox (
    id           BIGINT      PRIMARY KEY,             -- 同時作為事件 ID（消費端去重用）
    topic        TEXT        NOT NULL,
    key          BYTEA       NOT NULL,
    payload      BYTEA       NOT NULL,                -- protobuf 編碼的事件
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox;
DROP TABLE tweets;
