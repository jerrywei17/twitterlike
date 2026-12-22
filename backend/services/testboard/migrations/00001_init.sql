-- +goose Up
-- 狀態與環境的數值對應 twitterlike.testboard.v1 的 Status、Env。

-- 一次執行（一輪回歸測試）。
CREATE TABLE runs (
    id           BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    env          SMALLINT    NOT NULL,
    filter       TEXT        NOT NULL DEFAULT '',
    triggered_by TEXT        NOT NULL DEFAULT '',
    versions     JSONB       NOT NULL DEFAULT '{}',   -- 服務 → 版本
    status       SMALLINT    NOT NULL DEFAULT 1,      -- 執行中
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at  TIMESTAMPTZ
);

-- 功能（一個 Go 測試），以測試名稱跨執行識別。
CREATE TABLE features (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    test_name  TEXT        NOT NULL UNIQUE,
    domain     TEXT        NOT NULL,
    title      TEXT        NOT NULL,
    first_seen TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 某次執行中一個功能的結果；一個功能結果是一條 trace。
CREATE TABLE feature_results (
    id           BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id       BIGINT      NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    feature_id   BIGINT      NOT NULL REFERENCES features (id),
    trace_id     BYTEA       NOT NULL UNIQUE,
    status       SMALLINT    NOT NULL DEFAULT 1,
    started_at   TIMESTAMPTZ NOT NULL,
    duration_us  BIGINT      NOT NULL DEFAULT 0,
    failure      TEXT        NOT NULL DEFAULT '',
    -- 功能結束後再接收 span 到這個時間（非同步處理可能較晚結束）；執行中為 NULL。
    accept_spans_until TIMESTAMPTZ
);

CREATE INDEX feature_results_run_idx ON feature_results (run_id);
CREATE INDEX feature_results_feature_idx ON feature_results (feature_id, id DESC);

CREATE TABLE steps (
    feature_result_id BIGINT      NOT NULL REFERENCES feature_results (id) ON DELETE CASCADE,
    seq               INT         NOT NULL,
    name              TEXT        NOT NULL,
    span_id           BYTEA       NOT NULL,
    status            SMALLINT    NOT NULL,
    started_at        TIMESTAMPTZ NOT NULL,
    duration_us       BIGINT      NOT NULL,
    failure           TEXT        NOT NULL DEFAULT '',
    PRIMARY KEY (feature_result_id, seq)
);

-- 各服務送來、屬於某個功能結果的 span。時間以微秒存。
CREATE TABLE spans (
    trace_id          BYTEA    NOT NULL,
    span_id           BYTEA    NOT NULL,
    parent_span_id    BYTEA,
    feature_result_id BIGINT   NOT NULL REFERENCES feature_results (id) ON DELETE CASCADE,
    service           TEXT     NOT NULL,
    version           TEXT     NOT NULL DEFAULT '',
    kind              SMALLINT NOT NULL,                -- OTLP SpanKind
    name              TEXT     NOT NULL,
    start_us          BIGINT   NOT NULL,                -- Unix 微秒
    end_us            BIGINT   NOT NULL,
    error             BOOLEAN  NOT NULL DEFAULT false,
    status_message    TEXT     NOT NULL DEFAULT '',
    attrs             JSONB    NOT NULL DEFAULT '{}',
    PRIMARY KEY (trace_id, span_id)
);

CREATE INDEX spans_feature_result_idx ON spans (feature_result_id);

-- +goose Down
DROP TABLE spans;
DROP TABLE steps;
DROP TABLE feature_results;
DROP TABLE features;
DROP TABLE runs;
