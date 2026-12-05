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
SELECT user_id, email, code_hash, attempts, sent_at, expires_at, window_start, window_sends
FROM email_verifications
WHERE user_id = $1
FOR UPDATE;

-- name: UpsertEmailVerification :exec
INSERT INTO email_verifications (user_id, email, code_hash, attempts, sent_at, expires_at, window_start, window_sends)
VALUES ($1, $2, $3, 0, $4, $5, $6, $7)
ON CONFLICT (user_id) DO UPDATE
SET email = EXCLUDED.email,
    code_hash = EXCLUDED.code_hash,
    attempts = 0,
    sent_at = EXCLUDED.sent_at,
    expires_at = EXCLUDED.expires_at,
    window_start = EXCLUDED.window_start,
    window_sends = EXCLUDED.window_sends;

-- name: IncrementEmailVerificationAttempts :exec
UPDATE email_verifications SET attempts = attempts + 1
WHERE user_id = $1;

-- name: DeleteEmailVerification :exec
DELETE FROM email_verifications WHERE user_id = $1;

-- name: RevokeAllRefreshTokensForUser :execrows
UPDATE refresh_tokens
SET revoked_at = @revoked_at::TIMESTAMPTZ
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: GetCredentialByUserIDForUpdate :one
SELECT user_id, email, password_hash, email_verified, created_at
FROM credentials
WHERE user_id = $1
FOR UPDATE;

-- name: SetPasswordAndVerifyEmail :exec
UPDATE credentials
SET password_hash = $2, email_verified = true
WHERE user_id = $1;

-- name: PasswordResetStats :one
SELECT count(*)::INT AS sends,
       coalesce(max(created_at), 'epoch')::TIMESTAMPTZ AS last_sent
FROM password_resets
WHERE user_id = @user_id AND created_at > @since::TIMESTAMPTZ;

-- name: CreatePasswordReset :exec
INSERT INTO password_resets (id, user_id, token_hash, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetPasswordResetForUpdate :one
SELECT id, user_id, token_hash, created_at, expires_at, used_at
FROM password_resets
WHERE token_hash = $1
FOR UPDATE;

-- name: InvalidatePasswordResets :exec
UPDATE password_resets
SET used_at = @used_at::TIMESTAMPTZ
WHERE user_id = @user_id AND used_at IS NULL;

-- name: DeleteExpiredPasswordResets :execrows
DELETE FROM password_resets
WHERE expires_at < @before;

-- name: LockExpiredUnverifiedUsers :many
-- FOR UPDATE 會在鎖定後重新檢查條件：鎖定期間剛完成驗證的帳號不會被選中。
SELECT user_id
FROM credentials
WHERE NOT email_verified AND created_at < @before::TIMESTAMPTZ
ORDER BY created_at
LIMIT @max_rows
FOR UPDATE SKIP LOCKED;

-- name: DeleteRefreshTokensForUsers :exec
DELETE FROM refresh_tokens WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteEmailVerificationsForUsers :exec
DELETE FROM email_verifications WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: DeletePasswordResetsForUsers :exec
DELETE FROM password_resets WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteIdentitiesForUsers :exec
DELETE FROM identities WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteCredentials :exec
DELETE FROM credentials WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: GetAccessFlags :one
SELECT is_admin, suspended_at FROM credentials WHERE user_id = $1;

-- name: SetAdminByEmail :execrows
UPDATE credentials SET is_admin = @is_admin WHERE email = @email;

-- name: SuspendCredential :execrows
-- 只在尚未停權時更新（回傳 0 表示已停權或帳號不存在）。
UPDATE credentials SET suspended_at = @suspended_at WHERE user_id = @user_id AND suspended_at IS NULL;

-- 停權中的帳號（authctl 重新發出停權事件用）；鎖住這些列，同時進行的解除停權會等到交易結束。
-- name: LockSuspendedCredentials :many
SELECT user_id, suspended_at FROM credentials WHERE suspended_at IS NOT NULL ORDER BY user_id FOR UPDATE;

-- name: UnsuspendCredential :execrows
UPDATE credentials SET suspended_at = NULL WHERE user_id = @user_id AND suspended_at IS NOT NULL;

-- name: CredentialExists :one
SELECT EXISTS (SELECT 1 FROM credentials WHERE user_id = $1);
