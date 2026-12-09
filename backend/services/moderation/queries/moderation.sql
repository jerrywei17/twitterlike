-- name: UpsertOpenCase :one
-- 未處理的案件已存在時更新最近被檢舉的時間。
INSERT INTO cases (id, tweet_id, dm_message_id, user_id, tweet_text, message_text, message_image_count, status, last_report_at, sort_key, created_at)
VALUES (@id, @tweet_id, @dm_message_id, @user_id, @tweet_text, @message_text, @message_image_count, 1, @now, @sort_key, @now)
ON CONFLICT (tweet_id, dm_message_id, user_id) WHERE status = 1
DO UPDATE SET last_report_at = EXCLUDED.last_report_at, sort_key = EXCLUDED.sort_key
RETURNING id;

-- name: UpsertReport :exec
INSERT INTO reports (id, case_id, reporter_id, reason, comment, created_at)
VALUES (@id, @case_id, @reporter_id, @reason, @comment, @created_at)
ON CONFLICT (case_id, reporter_id)
DO UPDATE SET reason = EXCLUDED.reason, comment = EXCLUDED.comment, created_at = EXCLUDED.created_at;

-- name: RecountReports :exec
UPDATE cases SET report_count = (SELECT count(*) FROM reports WHERE case_id = @id) WHERE id = @id;

-- name: ListCases :many
SELECT * FROM cases
WHERE status = @status AND sort_key < @before_key
ORDER BY sort_key DESC
LIMIT @max_rows;

-- name: RecentReports :many
-- 每個案件最新的 @per_case 筆檢舉。
SELECT id, case_id, reporter_id, reason, comment, created_at FROM (
    SELECT r.*, row_number() OVER (PARTITION BY r.case_id ORDER BY r.created_at DESC, r.id DESC) AS rn
    FROM reports r
    WHERE r.case_id = ANY(@case_ids::BIGINT[])
) x
WHERE rn <= @per_case::INT
ORDER BY case_id, created_at DESC, id DESC;

-- name: GetCase :one
SELECT * FROM cases WHERE id = $1;

-- name: LockCase :one
SELECT * FROM cases WHERE id = $1 FOR UPDATE;

-- name: ResolveCase :exec
UPDATE cases
SET status = 2, action = @action, resolved_by = @resolved_by, resolved_at = @resolved_at, sort_key = @sort_key
WHERE id = @id;

-- name: ResolveOpenCasesOfUser :many
-- 停權時一併結案該帳號所有未處理的案件。
UPDATE cases
SET status = 2, action = @action, resolved_by = @resolved_by, resolved_at = @resolved_at, sort_key = @sort_key
WHERE user_id = @user_id AND status = 1
RETURNING id, tweet_id, dm_message_id, user_id, tweet_text;

-- name: ReporterIDsOfCase :many
SELECT reporter_id FROM reports WHERE case_id = $1 ORDER BY reporter_id;

-- name: InsertAction :exec
INSERT INTO actions (id, admin_id, action, user_id, tweet_id, dm_message_id, case_id, created_at)
VALUES (@id, @admin_id, @action, @user_id, @tweet_id, @dm_message_id, @case_id, @created_at);

-- name: DeleteCasesOfUser :exec
DELETE FROM cases WHERE user_id = $1;

-- name: DeleteReportsBy :many
DELETE FROM reports WHERE reporter_id = $1 RETURNING case_id;

-- name: RecountCases :exec
UPDATE cases c SET report_count = (SELECT count(*) FROM reports r WHERE r.case_id = c.id)
WHERE c.id = ANY(@ids::BIGINT[]);

-- name: DeleteEmptyOpenCases :exec
DELETE FROM cases WHERE id = ANY(@ids::BIGINT[]) AND status = 1 AND report_count = 0;

-- 稽核紀錄，最新在前；user_id 為 0 時不篩選。貼文、訊息文字取自案件（案件已刪除時為空）。
-- name: ListActions :many
SELECT a.id, a.admin_id, a.action, a.user_id, a.tweet_id, a.dm_message_id, a.case_id, a.created_at,
       COALESCE(c.tweet_text, '')::TEXT AS tweet_text, COALESCE(c.message_text, '')::TEXT AS message_text
FROM actions a
LEFT JOIN cases c ON c.id = a.case_id AND a.case_id <> 0
WHERE a.id < @before_id AND (@user_id::BIGINT = 0 OR a.user_id = @user_id::BIGINT)
ORDER BY a.id DESC
LIMIT @max_rows;
