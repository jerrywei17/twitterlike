-- +goose Up
-- libs/outbox：結案時發出 ReportCaseResolved（moderation.events.v1）。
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
