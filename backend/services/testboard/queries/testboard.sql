-- name: CreateRun :one
INSERT INTO runs (env, filter, triggered_by, versions)
VALUES (@env, @filter, @triggered_by, @versions)
RETURNING *;

-- name: GetRun :one
SELECT * FROM runs WHERE id = @id;

-- name: ListRuns :many
SELECT r.*,
       count(fr.id) FILTER (WHERE fr.status = 2)::BIGINT AS passed,
       count(fr.id) FILTER (WHERE fr.status = 3)::BIGINT AS failed,
       count(fr.id)::BIGINT AS total
FROM runs r
LEFT JOIN feature_results fr ON fr.run_id = r.id
WHERE @env::SMALLINT = 0 OR r.env = @env
GROUP BY r.id
ORDER BY r.id DESC
LIMIT @max_rows;

-- name: FinishRun :one
-- 有失敗的功能時為失敗，否則為通過。
UPDATE runs SET
    finished_at = now(),
    status = CASE WHEN EXISTS (SELECT 1 FROM feature_results WHERE run_id = @id AND status = 3) THEN 3 ELSE 2 END
WHERE id = @id
RETURNING *;

-- name: UpsertFeature :one
INSERT INTO features (test_name, domain, title)
VALUES (@test_name, @domain, @title)
ON CONFLICT (test_name) DO UPDATE SET domain = EXCLUDED.domain, title = EXCLUDED.title
RETURNING *;

-- name: CreateFeatureResult :one
INSERT INTO feature_results (run_id, feature_id, trace_id, started_at)
VALUES (@run_id, @feature_id, @trace_id, @started_at)
RETURNING id;

-- name: FinishFeatureResult :exec
UPDATE feature_results SET
    status = @status, duration_us = @duration_us, failure = @failure,
    accept_spans_until = now() + make_interval(secs => @grace_seconds::FLOAT8)
WHERE id = @id;

-- name: GetFeatureResult :one
SELECT fr.*, f.test_name, f.domain, f.title
FROM feature_results fr JOIN features f ON f.id = fr.feature_id
WHERE fr.id = @id;

-- name: ListFeatureResults :many
SELECT fr.*, f.test_name, f.domain, f.title,
       (SELECT count(*) FROM spans s WHERE s.feature_result_id = fr.id)::BIGINT AS span_count
FROM feature_results fr JOIN features f ON f.id = fr.feature_id
WHERE fr.run_id = @run_id
ORDER BY f.domain, fr.id;

-- name: AcceptingTraces :many
-- 仍在接收 span 的功能結果（執行中，或結束後的寬限期內）。
SELECT id, trace_id FROM feature_results
WHERE trace_id = ANY(@trace_ids::BYTEA[])
  AND (accept_spans_until IS NULL OR accept_spans_until > now());

-- name: UpsertStep :exec
INSERT INTO steps (feature_result_id, seq, name, span_id, status, started_at, duration_us, failure)
VALUES (@feature_result_id, @seq, @name, @span_id, @status, @started_at, @duration_us, @failure)
ON CONFLICT (feature_result_id, seq) DO UPDATE SET
    name = EXCLUDED.name, span_id = EXCLUDED.span_id, status = EXCLUDED.status,
    started_at = EXCLUDED.started_at, duration_us = EXCLUDED.duration_us, failure = EXCLUDED.failure;

-- name: ListSteps :many
SELECT * FROM steps WHERE feature_result_id = @feature_result_id ORDER BY seq;

-- name: InsertSpan :exec
-- 同一個 span 重送時（exporter 重試）忽略。
INSERT INTO spans (trace_id, span_id, parent_span_id, feature_result_id, service, version, kind, name, start_us, end_us, error, status_message, attrs)
VALUES (@trace_id, @span_id, @parent_span_id, @feature_result_id, @service, @version, @kind, @name, @start_us, @end_us, @error, @status_message, @attrs)
ON CONFLICT (trace_id, span_id) DO NOTHING;

-- name: ListSpans :many
SELECT * FROM spans WHERE feature_result_id = @feature_result_id ORDER BY start_us, span_id;

-- name: ResultsForRuns :many
SELECT fr.id, fr.run_id, fr.status, fr.duration_us, fr.failure, f.id AS feature_id, f.test_name, f.domain, f.title
FROM feature_results fr JOIN features f ON f.id = fr.feature_id
WHERE fr.run_id = ANY(@run_ids::BIGINT[]);

-- name: ServicesForResults :many
SELECT DISTINCT feature_result_id, service FROM spans
WHERE feature_result_id = ANY(@ids::BIGINT[])
ORDER BY feature_result_id, service;

-- name: RunningRun :one
-- 環境中尚未結束的最新一次執行。
SELECT * FROM runs WHERE env = @env AND finished_at IS NULL ORDER BY id DESC LIMIT 1;
