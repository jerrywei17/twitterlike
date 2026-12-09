package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/mailer"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/store"
)

const (
	VerificationCodeTTL    = 15 * time.Minute
	VerificationCooldown   = 60 * time.Second // 兩次寄送的最短間隔
	VerificationMaxAttempt = 5                // 每組驗證碼最多嘗試次數
	VerificationDailySends = 5                // 每 24 小時最多寄送次數（限制可猜測的總次數）
	verificationWindow     = 24 * time.Hour
	verificationCodeDigits = 6
)

var (
	ErrEmailAlreadyVerified = errors.New("email is already verified")
	ErrNoPendingCode        = errors.New("no pending verification code; request a new one")
	ErrCodeExpired          = errors.New("verification code expired; request a new one")
	ErrTooManyAttempts      = errors.New("too many attempts; request a new code")
	ErrInvalidCode          = errors.New("invalid verification code")
	ErrMailUnavailable      = errors.New("unable to send email; try again later")
)

// TooSoonError 表示距上次寄送太近。
type TooSoonError struct{ RetryAfter time.Duration }

func (e *TooSoonError) Error() string {
	return fmt.Sprintf("verification email sent recently; retry in %s", e.RetryAfter.Round(time.Second))
}

// Account 是帳號的登入相關資訊。
type Account struct {
	UserID          int64
	Email           string
	EmailVerified   bool
	HasPassword     bool
	LinkedProviders []string
	Admin           bool
}

// WithMailer 設定寄信方式。未設定時無法寄送驗證碼。
func (s *Service) WithMailer(m mailer.Mailer) *Service {
	s.mailer = m
	return s
}

// GetAccount 回傳帳號資訊。
func (s *Service) GetAccount(ctx context.Context, userID int64) (Account, error) {
	q := store.New(s.pool)
	cred, err := q.GetCredentialByUserID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrInvalidCredentials
	}
	if err != nil {
		return Account{}, fmt.Errorf("get credential: %w", err)
	}
	providers, err := q.ListIdentityProviders(ctx, userID)
	if err != nil {
		return Account{}, fmt.Errorf("list identities: %w", err)
	}
	flags, err := q.GetAccessFlags(ctx, userID)
	if err != nil {
		return Account{}, fmt.Errorf("get access flags: %w", err)
	}
	return Account{
		UserID:          cred.UserID,
		Email:           cred.Email,
		EmailVerified:   cred.EmailVerified,
		HasPassword:     cred.PasswordHash.Valid,
		LinkedProviders: providers,
		Admin:           flags.IsAdmin,
	}, nil
}

// SendEmailVerification 產生新驗證碼並寄出，回傳到期時間。
// 在交易中寄信：寄送失敗則不保存驗證碼，也不會因冷卻時間擋住重試。
func (s *Service) SendEmailVerification(ctx context.Context, userID int64) (time.Time, error) {
	if s.mailer == nil {
		return time.Time{}, ErrMailUnavailable
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	expires := now.Add(VerificationCodeTTL)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		cred, err := q.GetCredentialByUserID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCredentials
		}
		if err != nil {
			return fmt.Errorf("get credential: %w", err)
		}
		if cred.EmailVerified {
			return ErrEmailAlreadyVerified
		}
		windowStart, windowSends := now, int32(1)
		prev, err := q.GetEmailVerificationForUpdate(ctx, userID)
		switch {
		case err == nil:
			if wait := VerificationCooldown - now.Sub(prev.SentAt); wait > 0 {
				return &TooSoonError{RetryAfter: wait}
			}
			if now.Sub(prev.WindowStart) < verificationWindow {
				if prev.WindowSends >= VerificationDailySends {
					return &TooSoonError{RetryAfter: prev.WindowStart.Add(verificationWindow).Sub(now)}
				}
				windowStart, windowSends = prev.WindowStart, prev.WindowSends+1
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("get verification: %w", err)
		}

		code, err := newVerificationCode()
		if err != nil {
			return err
		}
		if err := q.UpsertEmailVerification(ctx, store.UpsertEmailVerificationParams{
			UserID:      userID,
			Email:       cred.Email,
			CodeHash:    hashCode(userID, code),
			SentAt:      now,
			ExpiresAt:   expires,
			WindowStart: windowStart,
			WindowSends: windowSends,
		}); err != nil {
			return fmt.Errorf("save verification: %w", err)
		}
		if err := s.mailer.Send(ctx, verificationEmail(cred.Email, code)); err != nil {
			slog.ErrorContext(ctx, "send verification email failed", "user_id", userID, "err", err)
			return ErrMailUnavailable
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

// VerifyEmail 比對驗證碼，正確則把帳號 email 標記為已驗證，並回傳反映已驗證狀態的新 access token。
func (s *Service) VerifyEmail(ctx context.Context, userID int64, code string) (string, time.Time, error) {
	if err := s.verifyEmail(ctx, userID, code); err != nil {
		return "", time.Time{}, err
	}
	return s.accessToken(ctx, store.New(s.pool), userID, true)
}

func (s *Service) verifyEmail(ctx context.Context, userID int64, code string) error {
	if len(code) != verificationCodeDigits {
		return ErrInvalidCode
	}
	now := s.now().UTC()
	var wrong bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		cred, err := q.GetCredentialByUserID(ctx, userID)
		if err != nil {
			return fmt.Errorf("get credential: %w", err)
		}
		if cred.EmailVerified {
			return ErrEmailAlreadyVerified
		}
		v, err := q.GetEmailVerificationForUpdate(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoPendingCode
		}
		if err != nil {
			return fmt.Errorf("get verification: %w", err)
		}
		if v.Email != cred.Email {
			// 寄出後帳號 email 已變更，這組碼作廢。
			return ErrNoPendingCode
		}
		if !now.Before(v.ExpiresAt) {
			return ErrCodeExpired
		}
		if v.Attempts >= VerificationMaxAttempt {
			return ErrTooManyAttempts
		}
		if subtle.ConstantTimeCompare(hashCode(userID, code), v.CodeHash) != 1 {
			// 錯誤次數必須寫入（commit），因此不以 error 結束交易。
			wrong = true
			return q.IncrementEmailVerificationAttempts(ctx, userID)
		}
		if err := q.MarkEmailVerified(ctx, store.MarkEmailVerifiedParams{UserID: userID, Email: v.Email}); err != nil {
			return err
		}
		return q.DeleteEmailVerification(ctx, userID)
	})
	if err != nil {
		return err
	}
	if wrong {
		return ErrInvalidCode
	}
	return nil
}

// sendInitialVerification 在註冊後寄出第一封驗證信；失敗只記錄，使用者可稍後重寄。
func (s *Service) sendInitialVerification(ctx context.Context, userID int64) {
	if s.mailer == nil {
		return
	}
	if _, err := s.SendEmailVerification(ctx, userID); err != nil {
		slog.WarnContext(ctx, "initial verification email not sent", "user_id", userID, "err", err)
	}
}

func newVerificationCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// hashCode 綁定 userID，避免不同帳號的同一組數字有相同雜湊。
func hashCode(userID int64, code string) []byte {
	h := sha256.Sum256([]byte(strconv.FormatInt(userID, 10) + ":" + code))
	return h[:]
}

func verificationEmail(to, code string) mailer.Message {
	return mailer.Message{
		To:      to,
		Subject: "twitterlike 驗證碼：" + code,
		Body: "你的 twitterlike 驗證碼是：\n\n    " + code + "\n\n" +
			"驗證碼 15 分鐘內有效。如果不是你本人操作，請忽略這封信。\n\n" +
			"Your twitterlike verification code is " + code + ". It expires in 15 minutes.\n",
	}
}
