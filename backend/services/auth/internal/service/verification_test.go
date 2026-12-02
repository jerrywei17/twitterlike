package service

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/twitterlike/backend/services/auth/internal/mailer"
)

type fakeMailer struct {
	mu   sync.Mutex
	err  error
	sent []mailer.Message
}

func (f *fakeMailer) Send(_ context.Context, m mailer.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

var codeRe = regexp.MustCompile(`\b(\d{6})\b`)

// lastCode 取出最後一封寄給 to 的驗證碼。
func (f *fakeMailer) lastCode(t *testing.T, to string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if f.sent[i].To == to {
			m := codeRe.FindStringSubmatch(f.sent[i].Body)
			if m == nil {
				t.Fatalf("no code in body %q", f.sent[i].Body)
			}
			return m[1]
		}
	}
	t.Fatalf("no email sent to %s", to)
	return ""
}

func (f *fakeMailer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func wrongCode(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func TestEmailVerification(t *testing.T) {
	svc, now := newTestService(t)
	m := &fakeMailer{}
	svc.WithMailer(m)
	ctx := context.Background()

	reg, err := svc.Register(ctx, "v@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	code := m.lastCode(t, "v@example.com")

	t.Run("register sends a code", func(t *testing.T) {
		acc, err := svc.GetAccount(ctx, reg.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if acc.Email != "v@example.com" || acc.EmailVerified || !acc.HasPassword || len(acc.LinkedProviders) != 0 {
			t.Fatalf("account = %+v", acc)
		}
	})

	t.Run("resend within cooldown is rejected", func(t *testing.T) {
		_, err := svc.SendEmailVerification(ctx, reg.UserID)
		var tooSoon *TooSoonError
		if !errors.As(err, &tooSoon) || tooSoon.RetryAfter <= 0 || tooSoon.RetryAfter > VerificationCooldown {
			t.Fatalf("err = %v, want TooSoonError", err)
		}
	})

	t.Run("wrong code then right code", func(t *testing.T) {
		if err := svc.VerifyEmail(ctx, reg.UserID, wrongCode(code)); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("err = %v, want ErrInvalidCode", err)
		}
		var attempts int
		_ = svc.pool.QueryRow(ctx, `SELECT attempts FROM email_verifications WHERE user_id = $1`, reg.UserID).Scan(&attempts)
		if attempts != 1 {
			t.Fatalf("attempts = %d, want 1 (wrong guess must be persisted)", attempts)
		}
		for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
			if err := svc.VerifyEmail(ctx, reg.UserID, bad); !errors.Is(err, ErrInvalidCode) {
				t.Errorf("code %q: err = %v", bad, err)
			}
		}
		if err := svc.VerifyEmail(ctx, reg.UserID, code); err != nil {
			t.Fatal(err)
		}
		acc, _ := svc.GetAccount(ctx, reg.UserID)
		if !acc.EmailVerified {
			t.Fatal("email not verified")
		}
	})

	t.Run("already verified", func(t *testing.T) {
		if err := svc.VerifyEmail(ctx, reg.UserID, code); !errors.Is(err, ErrEmailAlreadyVerified) {
			t.Errorf("verify again: err = %v", err)
		}
		*now = now.Add(2 * VerificationCooldown)
		if _, err := svc.SendEmailVerification(ctx, reg.UserID); !errors.Is(err, ErrEmailAlreadyVerified) {
			t.Errorf("send again: err = %v", err)
		}
	})

	t.Run("verified email enables google auto-link", func(t *testing.T) {
		svc.WithGoogle(fakeGoogle{"g": gClaims("g-v", "v@example.com")})
		got, newUser, err := svc.SignInWithGoogle(ctx, "g", "")
		if err != nil || newUser || got.UserID != reg.UserID {
			t.Fatalf("user %d newUser=%v err=%v; want %d", got.UserID, newUser, err, reg.UserID)
		}
		acc, _ := svc.GetAccount(ctx, reg.UserID)
		if len(acc.LinkedProviders) != 1 || acc.LinkedProviders[0] != ProviderGoogle {
			t.Errorf("linked providers = %v", acc.LinkedProviders)
		}
	})
}

func TestEmailVerificationLimits(t *testing.T) {
	svc, now := newTestService(t)
	m := &fakeMailer{}
	svc.WithMailer(m)
	ctx := context.Background()

	t.Run("too many attempts locks the code", func(t *testing.T) {
		reg, _ := svc.Register(ctx, "a@example.com", "correct horse")
		code := m.lastCode(t, "a@example.com")
		for range VerificationMaxAttempt {
			if err := svc.VerifyEmail(ctx, reg.UserID, wrongCode(code)); !errors.Is(err, ErrInvalidCode) {
				t.Fatalf("err = %v", err)
			}
		}
		if err := svc.VerifyEmail(ctx, reg.UserID, code); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("correct code after lockout: err = %v, want ErrTooManyAttempts", err)
		}
		// 重寄後可以用新的碼
		*now = now.Add(VerificationCooldown)
		if _, err := svc.SendEmailVerification(ctx, reg.UserID); err != nil {
			t.Fatal(err)
		}
		newCode := m.lastCode(t, "a@example.com")
		if newCode != code {
			if err := svc.VerifyEmail(ctx, reg.UserID, code); !errors.Is(err, ErrInvalidCode) {
				t.Errorf("old code after resend: err = %v, want ErrInvalidCode", err)
			}
		}
		if err := svc.VerifyEmail(ctx, reg.UserID, newCode); err != nil {
			t.Fatalf("new code: %v", err)
		}
	})

	t.Run("expired code", func(t *testing.T) {
		reg, _ := svc.Register(ctx, "b@example.com", "correct horse")
		code := m.lastCode(t, "b@example.com")
		*now = now.Add(VerificationCodeTTL + time.Second)
		if err := svc.VerifyEmail(ctx, reg.UserID, code); !errors.Is(err, ErrCodeExpired) {
			t.Fatalf("err = %v, want ErrCodeExpired", err)
		}
	})

	t.Run("no pending code", func(t *testing.T) {
		svc.WithMailer(nil)
		reg, _ := svc.Register(ctx, "c@example.com", "correct horse")
		svc.WithMailer(m)
		if err := svc.VerifyEmail(ctx, reg.UserID, "123456"); !errors.Is(err, ErrNoPendingCode) {
			t.Fatalf("err = %v, want ErrNoPendingCode", err)
		}
	})

	t.Run("mail failure: register still succeeds, nothing saved, retry not blocked", func(t *testing.T) {
		failing := &fakeMailer{err: errors.New("smtp down")}
		svc.WithMailer(failing)
		reg, err := svc.Register(ctx, "d@example.com", "correct horse")
		if err != nil {
			t.Fatalf("register should succeed when mail fails: %v", err)
		}
		var n int
		_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM email_verifications WHERE user_id = $1`, reg.UserID).Scan(&n)
		if n != 0 {
			t.Fatalf("verification saved although email failed")
		}
		if _, err := svc.SendEmailVerification(ctx, reg.UserID); !errors.Is(err, ErrMailUnavailable) {
			t.Fatalf("err = %v, want ErrMailUnavailable", err)
		}
		// 郵件恢復後立即可重寄（沒有被冷卻時間擋住）
		svc.WithMailer(m)
		before := m.count()
		if _, err := svc.SendEmailVerification(ctx, reg.UserID); err != nil {
			t.Fatalf("retry after mail recovered: %v", err)
		}
		if m.count() != before+1 {
			t.Fatal("email not sent on retry")
		}
	})
}

func TestVerificationCodeFormat(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newVerificationCode()
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^\d{6}$`).MatchString(c) {
			t.Fatalf("code %q is not 6 digits", c)
		}
		seen[c] = true
	}
	if len(seen) < 190 {
		t.Fatalf("codes not random enough: %d unique of 200", len(seen))
	}
}
