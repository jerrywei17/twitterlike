package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/mailer"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/password"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/store"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/token"
)

const (
	PasswordResetTTL        = time.Hour
	PasswordResetCooldown   = 60 * time.Second
	PasswordResetDailySends = 5
)

var ErrInvalidResetToken = errors.New("invalid or expired password reset link")

// WithPasswordResetURL 設定重設密碼頁面（web）的 URL，信中連結為 <url>?token=<token>。
func (s *Service) WithPasswordResetURL(u string) *Service {
	s.resetURL = u
	return s
}

// RequestPasswordReset 若 email 有對應帳號，寄出重設密碼連結。
// 帳號不存在、或寄送過於頻繁時不回報錯誤（不透露帳號狀態、避免被用來轟炸信箱）。
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if s.mailer == nil || s.resetURL == "" {
		return ErrMailUnavailable
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		cred, err := q.GetCredentialByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get credential: %w", err)
		}
		// 鎖住帳號，讓同一帳號的併發請求依序檢查頻率限制。
		if _, err := q.GetCredentialByUserIDForUpdate(ctx, cred.UserID); err != nil {
			return fmt.Errorf("lock credential: %w", err)
		}
		stats, err := q.PasswordResetStats(ctx, store.PasswordResetStatsParams{
			UserID: cred.UserID, Since: now.Add(-24 * time.Hour),
		})
		if err != nil {
			return fmt.Errorf("reset stats: %w", err)
		}
		if stats.Sends >= PasswordResetDailySends || now.Sub(stats.LastSent) < PasswordResetCooldown {
			slog.InfoContext(ctx, "password reset request throttled", "user_id", cred.UserID)
			return nil
		}

		plain, hash, err := token.NewRefreshToken() // 同樣是 256-bit 隨機不透明 token
		if err != nil {
			return err
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if err := q.CreatePasswordReset(ctx, store.CreatePasswordResetParams{
			ID: id, UserID: cred.UserID, TokenHash: hash, CreatedAt: now, ExpiresAt: now.Add(PasswordResetTTL),
		}); err != nil {
			return fmt.Errorf("save reset: %w", err)
		}
		if err := s.mailer.Send(ctx, passwordResetEmail(cred.Email, s.resetLink(plain))); err != nil {
			slog.ErrorContext(ctx, "send password reset email failed", "user_id", cred.UserID, "err", err)
			return ErrMailUnavailable
		}
		return nil
	})
}

// ResetPassword 以重設 token 設定新密碼。成功後：token 作廢、帳號所有 refresh token 撤銷、
// email 視為已驗證（能收到信即證明擁有該信箱）。
func (s *Service) ResetPassword(ctx context.Context, resetToken, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if resetToken == "" {
		return ErrInvalidResetToken
	}
	hash, err := password.Hash(newPassword, s.hashParams)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.GetPasswordResetForUpdate(ctx, token.HashRefreshToken(resetToken))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidResetToken
		}
		if err != nil {
			return fmt.Errorf("get reset: %w", err)
		}
		if r.UsedAt.Valid || !now.Before(r.ExpiresAt) {
			return ErrInvalidResetToken
		}
		if err := q.SetPasswordAndVerifyEmail(ctx, store.SetPasswordAndVerifyEmailParams{
			UserID: r.UserID, PasswordHash: pgtype.Text{String: hash, Valid: true},
		}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.InvalidatePasswordResets(ctx, store.InvalidatePasswordResetsParams{UsedAt: now, UserID: r.UserID}); err != nil {
			return fmt.Errorf("invalidate resets: %w", err)
		}
		n, err := q.RevokeAllRefreshTokensForUser(ctx, store.RevokeAllRefreshTokensForUserParams{RevokedAt: now, UserID: r.UserID})
		if err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if err := q.DeleteEmailVerification(ctx, r.UserID); err != nil {
			return fmt.Errorf("delete pending verification: %w", err)
		}
		slog.InfoContext(ctx, "password reset", "user_id", r.UserID, "sessions_revoked", n)
		return nil
	})
}

func (s *Service) resetLink(tok string) string {
	u, err := url.Parse(s.resetURL)
	if err != nil {
		return s.resetURL + "?token=" + url.QueryEscape(tok)
	}
	q := u.Query()
	q.Set("token", tok)
	u.RawQuery = q.Encode()
	return u.String()
}

func passwordResetEmail(to, link string) mailer.Message {
	return mailer.Message{
		To:      to,
		Subject: "重設你的 twitterlike 密碼",
		Body: "我們收到重設 twitterlike 密碼的要求。請在 1 小時內開啟以下連結設定新密碼：\n\n" +
			link + "\n\n" +
			"如果不是你本人操作，請忽略這封信，你的密碼不會改變。\n\n" +
			"To reset your twitterlike password, open the link above within 1 hour. " +
			"If you didn't request this, you can ignore this email.\n",
	}
}
