-- name: CreateMedia :exec
INSERT INTO media (id, owner_id, purpose, state, created_at)
VALUES (@id, @owner_id, @purpose, 1, @created_at);

-- name: GetMedia :one
SELECT * FROM media WHERE id = $1;

-- 只有仍在 PENDING 時才更新：並行的 CompleteUpload 只有一個會成功。
-- name: MarkReady :one
UPDATE media
SET state = 2, width = @width, height = @height, ready_at = @ready_at
WHERE id = @id AND state = 1
RETURNING *;

-- name: ListMediaOfOwner :many
SELECT id, state FROM media WHERE owner_id = @owner_id ORDER BY id LIMIT @max_rows;

-- name: DeleteMedia :exec
DELETE FROM media WHERE id = ANY(@ids::BIGINT[]);

-- name: ListExpiredPending :many
SELECT id FROM media WHERE state = 1 AND created_at < @before ORDER BY created_at LIMIT @max_rows;

-- 只刪仍在 PENDING 的（列出後才完成的不刪）。
-- name: DeletePendingMedia :many
DELETE FROM media WHERE id = ANY(@ids::BIGINT[]) AND state = 1 RETURNING id;
