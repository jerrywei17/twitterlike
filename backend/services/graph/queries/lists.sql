-- name: CountOwnedLists :one
SELECT count(*)::INT FROM lists WHERE owner_id = $1;

-- name: InsertList :exec
INSERT INTO lists (id, owner_id, name, description, private, created_at)
VALUES (@id, @owner_id, @name, @description, @private, @created_at);

-- name: GetList :one
SELECT l.id, l.owner_id, l.name, l.description, l.private, l.created_at,
       (SELECT count(*) FROM list_members m WHERE m.list_id = l.id)::INT AS member_count
FROM lists l WHERE l.id = $1;

-- name: LockList :one
SELECT * FROM lists WHERE id = $1 FOR UPDATE;

-- name: UpdateList :exec
UPDATE lists
SET name        = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    private     = COALESCE(sqlc.narg('private'), private)
WHERE id = @id;

-- name: DeleteList :exec
DELETE FROM lists WHERE id = $1;

-- name: ListsOfOwner :many
SELECT l.id, l.owner_id, l.name, l.description, l.private, l.created_at,
       (SELECT count(*) FROM list_members m WHERE m.list_id = l.id)::INT AS member_count
FROM lists l WHERE l.owner_id = $1
ORDER BY l.id DESC;

-- name: ListsContaining :many
-- owner 的列表中，包含 user 的那些。
SELECT m.list_id FROM list_members m JOIN lists l ON l.id = m.list_id
WHERE l.owner_id = @owner_id AND m.user_id = @user_id;

-- name: CountListMembers :one
SELECT count(*)::INT FROM list_members WHERE list_id = $1;

-- name: InsertListMember :exec
INSERT INTO list_members (list_id, user_id, id, created_at)
VALUES (@list_id, @user_id, @id, @created_at)
ON CONFLICT DO NOTHING;

-- name: IsListMember :one
SELECT EXISTS (SELECT 1 FROM list_members WHERE list_id = @list_id AND user_id = @user_id);

-- name: DeleteListMember :execrows
DELETE FROM list_members WHERE list_id = @list_id AND user_id = @user_id;

-- name: ListListMembers :many
SELECT user_id, id FROM list_members
WHERE list_id = @list_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: DeleteListMembershipsBetween :exec
-- 封鎖：雙方從彼此的列表中移除。
DELETE FROM list_members m USING lists l
WHERE m.list_id = l.id
  AND ((l.owner_id = @a AND m.user_id = @b) OR (l.owner_id = @b AND m.user_id = @a));

-- name: DeleteListsOfOwner :exec
DELETE FROM lists WHERE owner_id = $1;

-- name: DeleteListMembershipsOfUser :exec
DELETE FROM list_members WHERE user_id = $1;

-- name: BatchGetLists :many
SELECT l.id, l.owner_id, l.name, l.description, l.private, l.created_at,
       (SELECT count(*) FROM list_members m WHERE m.list_id = l.id)::INT AS member_count
FROM lists l WHERE l.id = ANY(@ids::BIGINT[]);
