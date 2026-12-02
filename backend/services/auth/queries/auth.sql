-- name: CreateCredential :exec
INSERT INTO credentials (user_id, email, password_hash, email_verified, created_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetCredentialByEmail :one
SELECT user_id, email, password_hash, email_verified, created_at
FROM credentials
WHERE email = $1;

-- name: MarkEmailVerified :exec
UPDATE credentials SET email_verified = true
WHERE user_id = $1 AND email = $2;

-- name: GetIdentity :one
SELECT provider, subject, user_id, email, created_at
FROM identities
WHERE provider = $1 AND subject = $2;

-- name: CreateIdentity :exec
INSERT INTO identities (provider, subject, user_id, email, created_at)
VALUES ($1, $2, $3, $4, $5);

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

-- name: GetCredentialByUserID :one
SELECT user_id, email, password_hash, email_verified, created_at
FROM credentials
WHERE user_id = $1;

-- name: ListIdentityProviders :many
SELECT provider FROM identities
WHERE user_id = $1
ORDER BY provider;

-- name: GetEmailVerificationForUpdate :one
SELECT user_id, email, code_hash, attempts, sent_at, expires_at
FROM email_verifications
WHERE user_id = $1
FOR UPDATE;

-- name: UpsertEmailVerification :exec
INSERT INTO email_verifications (user_id, email, code_hash, attempts, sent_at, expires_at)
VALUES ($1, $2, $3, 0, $4, $5)
ON CONFLICT (user_id) DO UPDATE
SET email = EXCLUDED.email,
    code_hash = EXCLUDED.code_hash,
    attempts = 0,
    sent_at = EXCLUDED.sent_at,
    expires_at = EXCLUDED.expires_at;

-- name: IncrementEmailVerificationAttempts :exec
UPDATE email_verifications SET attempts = attempts + 1
WHERE user_id = $1;

-- name: DeleteEmailVerification :exec
DELETE FROM email_verifications WHERE user_id = $1;
