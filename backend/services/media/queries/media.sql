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

-- 開始背景轉檔：PENDING，或轉檔中但已逾時（服務重啟而中斷）的才更新；並行的呼叫只有一個會成功。
-- name: MarkProcessing :one
UPDATE media
SET state = 3, processing_at = @now
WHERE id = @id AND (state = 1 OR (state = 3 AND processing_at < @stale_before))
RETURNING *;

-- 只有本次轉檔（processing_at 相符）仍在進行時才更新：逾時後被重新開始的舊轉檔不會覆寫結果。
-- name: MarkVideoReady :one
UPDATE media
SET state = 2, width = @width, height = @height, duration_ms = @duration_ms, ready_at = @ready_at
WHERE id = @id AND state = 3 AND processing_at = @processing_at
RETURNING *;

-- name: MarkFailed :execrows
UPDATE media
SET state = 4, failure = @failure
WHERE id = @id AND state = 3 AND processing_at = @processing_at;

-- name: ListMediaOfOwner :many
SELECT id, purpose FROM media WHERE owner_id = @owner_id ORDER BY id LIMIT @max_rows;

-- name: BatchGetMedia :many
SELECT * FROM media WHERE id = ANY(@ids::BIGINT[]);

-- 只附加自己已完成、尚未使用的貼文媒體（圖片、影片、GIF）；重複處理同一事件時不會更新任何列。
-- name: AttachToTweet :execrows
UPDATE media SET tweet_id = @tweet_id
WHERE id = ANY(@ids::BIGINT[]) AND owner_id = @owner_id AND purpose IN (2, 3, 4) AND state = 2 AND tweet_id IS NULL;

-- 只附加自己已完成、尚未使用的私訊圖片；重複處理同一事件時不會更新任何列。一對一時 peer_id、群組時 group_id 有值。
-- name: AttachToDirectMessage :execrows
UPDATE media SET dm_message_id = @message_id, dm_peer_id = sqlc.narg('peer_id'), dm_group_id = sqlc.narg('group_id')
WHERE id = ANY(@ids::BIGINT[]) AND owner_id = @owner_id AND purpose = 6 AND state = 2 AND dm_message_id IS NULL;

-- 對方傳給 user_id 的私訊圖片（user_id 刪除帳號時，對話整個刪除）。
-- name: ListDirectMessageMediaFrom :many
SELECT id, purpose FROM media WHERE dm_peer_id = @peer_id ORDER BY id LIMIT @max_rows;

-- name: ListMediaOfTweet :many
SELECT id, purpose FROM media WHERE tweet_id = @tweet_id AND owner_id = @owner_id;

-- 個人檔案用的媒體（頭像、封面）：確認擁有者與用途後才刪除。
-- name: GetProfileMedia :one
SELECT id, purpose FROM media WHERE id = @id AND owner_id = @owner_id AND purpose IN (1, 5);

-- name: DeleteMedia :exec
DELETE FROM media WHERE id = ANY(@ids::BIGINT[]);

-- 逾期未完成（含轉檔中、失敗）的上傳，以及沒有用上的貼文媒體與私訊圖片。
-- name: ListExpired :many
SELECT id FROM media
WHERE created_at < @before AND (state <> 2 OR (purpose IN (2, 3, 4) AND tweet_id IS NULL) OR (purpose = 6 AND dm_message_id IS NULL))
ORDER BY created_at
LIMIT @max_rows;

-- 再檢查一次條件：列出後才完成的頭像、才附加到貼文的圖片不刪。
-- name: DeleteExpired :many
DELETE FROM media
WHERE id = ANY(@ids::BIGINT[]) AND (state <> 2 OR (purpose IN (2, 3, 4) AND tweet_id IS NULL) OR (purpose = 6 AND dm_message_id IS NULL))
RETURNING id, purpose;

-- 上傳超過保留期、還沒確認正在使用的頭像與封面。
-- name: ListUnconfirmedProfileMedia :many
SELECT id, owner_id, purpose FROM media
WHERE purpose IN (1, 5) AND state = 2 AND NOT in_use AND created_at < @before
ORDER BY created_at
LIMIT @max_rows;

-- name: MarkInUse :exec
UPDATE media SET in_use = true WHERE id = ANY(@ids::BIGINT[]);

-- 再檢查一次條件：已確認使用中的不刪。
-- name: DeleteUnusedProfileMedia :many
DELETE FROM media
WHERE id = ANY(@ids::BIGINT[]) AND purpose IN (1, 5) AND NOT in_use
RETURNING id, purpose;

-- name: ListMediaOfDirectMessage :many
SELECT id, purpose FROM media WHERE dm_message_id = @message_id AND owner_id = @owner_id AND purpose = 6;

-- name: ListMediaOfDirectMessageGroup :many
SELECT id, purpose FROM media WHERE dm_group_id = @group_id ORDER BY id LIMIT @max_rows;

-- name: InsertDeletedDirectMessageGroup :exec
INSERT INTO deleted_dm_groups (group_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: IsDirectMessageGroupDeleted :one
SELECT EXISTS (SELECT 1 FROM deleted_dm_groups WHERE group_id = $1);
