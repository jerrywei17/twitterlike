-- +goose Up
-- 略過的推薦：這些人不再出現在 dismisser 的推薦中。每人保留最近的 1000 筆（見 PruneSuggestionDismissals）。
CREATE TABLE suggestion_dismissals (
    dismisser_id BIGINT      NOT NULL,
    dismissed_id BIGINT      NOT NULL,
    id           BIGINT      NOT NULL,  -- Snowflake，依略過時間清除較舊的
    created_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (dismisser_id, dismissed_id),
    CHECK (dismisser_id <> dismissed_id)
);
CREATE INDEX suggestion_dismissals_dismisser_id_id_idx ON suggestion_dismissals (dismisser_id, id DESC);
CREATE INDEX suggestion_dismissals_dismissed_id_idx ON suggestion_dismissals (dismissed_id);

-- +goose Down
DROP TABLE suggestion_dismissals;
