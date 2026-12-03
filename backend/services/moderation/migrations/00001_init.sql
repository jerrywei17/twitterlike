-- +goose Up
-- 案件：同一對象（貼文，或 tweet_id = 0 的帳號）未處理的檢舉合併成一個案件。
CREATE TABLE cases (
    id             BIGINT      PRIMARY KEY,
    tweet_id       BIGINT      NOT NULL DEFAULT 0,  -- 帳號案件為 0
    user_id        BIGINT      NOT NULL,            -- 被檢舉的帳號（貼文案件為作者）
    tweet_text     TEXT        NOT NULL DEFAULT '', -- 第一次被檢舉時的貼文文字
    status         SMALLINT    NOT NULL,            -- 1 未處理、2 已處理（CaseStatus）
    report_count   INT         NOT NULL DEFAULT 0,
    last_report_at TIMESTAMPTZ NOT NULL,
    -- 列表排序與分頁游標：未處理時為最近一筆檢舉的 ID，處理後為處理時產生的 ID。
    sort_key       BIGINT      NOT NULL,
    action         SMALLINT    NOT NULL DEFAULT 0,  -- ModerationAction
    resolved_by    BIGINT      NOT NULL DEFAULT 0,
    resolved_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX cases_open_target_idx ON cases (tweet_id, user_id) WHERE status = 1;
CREATE INDEX cases_status_sort_idx ON cases (status, sort_key DESC);
CREATE INDEX cases_user_idx ON cases (user_id);

CREATE TABLE reports (
    id          BIGINT      PRIMARY KEY,
    case_id     BIGINT      NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    reporter_id BIGINT      NOT NULL,
    reason      SMALLINT    NOT NULL,
    comment     TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    UNIQUE (case_id, reporter_id)
);

CREATE INDEX reports_reporter_idx ON reports (reporter_id);

-- 管理動作紀錄（稽核用）。
CREATE TABLE actions (
    id         BIGINT      PRIMARY KEY,
    admin_id   BIGINT      NOT NULL,
    action     SMALLINT    NOT NULL,                -- ModerationAction；4 = 解除停權
    user_id    BIGINT      NOT NULL,
    tweet_id   BIGINT      NOT NULL DEFAULT 0,
    case_id    BIGINT      NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE actions;
DROP TABLE reports;
DROP TABLE cases;
