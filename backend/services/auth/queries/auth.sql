-- name: CreateCredential :exec
INSERT INTO credentials (user_id, email, password_hash, created_at)
VALUES ($1, $2, $3, $4);

-- name: GetCredentialByEmail :one
SELECT user_id, email, password_hash, created_at
FROM credentials
WHERE email = $1;

-- name: CreateRefreshToken :exec
INSERT INTO refresh_tokens (id, user_id, family_id, token_hash, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetRefreshTokenForUpdate :one
SELECT id, user_id, family_id, token_hash, created_at, expires_at, revoked_at
FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens
SET revoked_at = @revoked_at::TIMESTAMPTZ
WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeRefreshTokenFamily :execrows
UPDATE refresh_tokens
SET revoked_at = @revoked_at::TIMESTAMPTZ
WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: DeleteExpiredRefreshTokens :execrows
DELETE FROM refresh_tokens
WHERE expires_at < @before;
