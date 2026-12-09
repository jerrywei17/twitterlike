package service

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
)

var linkRe = regexp.MustCompile(`https?://\S+`)

// lastResetToken 取出最後一封寄給 to 的重設連結中的 token。
func (f *fakeMailer) lastResetToken(t *testing.T, to string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if f.sent[i].To == to {
			link := linkRe.FindString(f.sent[i].Body)
			u, err := url.Parse(link)
			if err != nil || u.Query().Get("token") == "" {
				continue // 可能是驗證碼信
			}
			if u.Path != "/reset-password" {
				t.Fatalf("unexpected reset link %q", link)
			}
			return u.Query().Get("token")
		}
	}
	t.Fatalf("no reset email sent to %s", to)
	return ""
}

func newResetService(t *testing.T) (*Service, *fakeMailer, *time.Time) {
	svc, now := newTestService(t)
	m := &fakeMailer{}
	svc.WithMailer(m).WithPasswordResetURL("https://app.example.com/reset-password")
	return svc, m, now
}

func TestPasswordReset(t *testing.T) {
	svc, m, now := newResetService(t)
	ctx := context.Background()
	reg, _ := svc.Register(ctx, "r@example.com", "old password")
	other, _ := svc.Login(ctx, "r@example.com", "old password") // 另一台裝置

	t.Run("unknown email succeeds silently", func(t *testing.T) {
		before := m.count()
		for _, e := range []string{"nobody@example.com", "not-an-email"} {
			if err := svc.RequestPasswordReset(ctx, e); err != nil {
				t.Fatalf("%s: %v", e, err)
			}
		}
		if m.count() != before {
			t.Fatal("email sent for unknown account")
		}
	})

	if err := svc.RequestPasswordReset(ctx, " R@Example.com "); err != nil {
		t.Fatal(err)
	}
	tok := m.lastResetToken(t, "r@example.com")

	t.Run("second request within cooldown is silently ignored", func(t *testing.T) {
		before := m.count()
		if err := svc.RequestPasswordReset(ctx, "r@example.com"); err != nil {
			t.Fatal(err)
		}
		if m.count() != before {
			t.Fatal("email sent within cooldown")
		}
	})

	t.Run("weak password rejected without consuming token", func(t *testing.T) {
		if err := svc.ResetPassword(ctx, tok, "short"); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("bad token", func(t *testing.T) {
		if err := svc.ResetPassword(ctx, "garbage", "new password"); !errors.Is(err, ErrInvalidResetToken) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("reset succeeds and logs out everywhere", func(t *testing.T) {
		if err := svc.ResetPassword(ctx, tok, "new password"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Login(ctx, "r@example.com", "old password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("old password: err = %v", err)
		}
		if _, err := svc.Login(ctx, "r@example.com", "new password"); err != nil {
			t.Errorf("new password: %v", err)
		}
		for name, rt := range map[string]string{"register session": reg.RefreshToken, "other device": other.RefreshToken} {
			if _, err := svc.Refresh(ctx, rt); !errors.Is(err, ErrInvalidRefreshToken) {
				t.Errorf("%s still valid: err = %v", name, err)
			}
		}
		acc, _ := svc.GetAccount(ctx, reg.UserID)
		if !acc.EmailVerified {
			t.Error("email not verified after reset")
		}
	})

	t.Run("token is single use", func(t *testing.T) {
		if err := svc.ResetPassword(ctx, tok, "another password"); !errors.Is(err, ErrInvalidResetToken) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("expired token", func(t *testing.T) {
		*now = now.Add(PasswordResetCooldown)
		if err := svc.RequestPasswordReset(ctx, "r@example.com"); err != nil {
			t.Fatal(err)
		}
		tok := m.lastResetToken(t, "r@example.com")
		*now = now.Add(PasswordResetTTL + time.Second)
		if err := svc.ResetPassword(ctx, tok, "another password"); !errors.Is(err, ErrInvalidResetToken) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("daily cap", func(t *testing.T) {
		*now = now.Add(48 * time.Hour)
		before := m.count()
		for range PasswordResetDailySends + 2 {
			if err := svc.RequestPasswordReset(ctx, "r@example.com"); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(PasswordResetCooldown)
		}
		if got := m.count() - before; got != PasswordResetDailySends {
			t.Fatalf("sent %d reset emails in a day, want %d", got, PasswordResetDailySends)
		}
	})
}

func TestPasswordResetGoogleOnlyAccountCanSetPassword(t *testing.T) {
	svc, m, _ := newResetService(t)
	svc.WithGoogle(fakeGoogle{"g": gClaims("g-1", "gonly@gmail.com")})
	ctx := context.Background()
	if _, _, err := svc.SignInWithGoogle(ctx, "g", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestPasswordReset(ctx, "gonly@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, m.lastResetToken(t, "gonly@gmail.com"), "now with password"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "gonly@gmail.com", "now with password"); err != nil {
		t.Fatal(err)
	}
}

// 攻擊者先用受害者 email 註冊；受害者以「忘記密碼」取回帳號，攻擊者失去所有存取。
func TestSquattedAccountRecoveredByOwner(t *testing.T) {
	svc, m, _ := newResetService(t)
	svc.WithGoogle(fakeGoogle{"attacker-google": gClaims("g-attacker", "attacker@gmail.com")})
	ctx := context.Background()

	attacker, err := svc.Register(ctx, "victim@example.com", "attacker pass")
	if err != nil {
		t.Fatal(err)
	}
	// 攻擊者無法綁上自己的 Google 帳號來保留後門
	if _, _, err := svc.LinkGoogle(ctx, attacker.UserID, "attacker-google", ""); !errors.Is(err, ErrLinkRequiresVerifiedEmail) {
		t.Fatalf("attacker link: err = %v", err)
	}

	// 受害者重設密碼（信寄到受害者信箱）
	if err := svc.RequestPasswordReset(ctx, "victim@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, m.lastResetToken(t, "victim@example.com"), "victim's password"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "victim@example.com", "attacker pass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("attacker password still works: %v", err)
	}
	if _, err := svc.Refresh(ctx, attacker.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("attacker session still valid: %v", err)
	}
	victim, err := svc.Login(ctx, "victim@example.com", "victim's password")
	if err != nil || !claimsOf(t, victim.AccessToken).EmailVerified {
		t.Fatalf("victim login: %v (verified=%v)", err, err == nil && claimsOf(t, victim.AccessToken).EmailVerified)
	}
}

func TestDeleteExpiredUnverified(t *testing.T) {
	svc, m, now := newResetService(t)
	ctx := context.Background()
	const ttl = 7 * 24 * time.Hour

	stale, _ := svc.Register(ctx, "stale@example.com", "correct horse")
	verified, _ := svc.Register(ctx, "verified@example.com", "correct horse")
	if _, _, err := svc.VerifyEmail(ctx, verified.UserID, m.lastCode(t, "verified@example.com")); err != nil {
		t.Fatal(err)
	}
	_ = svc.RequestPasswordReset(ctx, "stale@example.com") // 留下關聯資料，確認一併刪除

	*now = now.Add(ttl - time.Hour)
	fresh, _ := svc.Register(ctx, "fresh@example.com", "correct horse")
	*now = now.Add(2 * time.Hour) // stale 超過 7 天；fresh 只有 1 小時

	n, err := svc.DeleteExpiredUnverified(ctx, ttl)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted %d, want 1", n)
	}
	if _, err := svc.GetAccount(ctx, stale.UserID); err == nil {
		t.Error("stale account still exists")
	}
	if _, err := svc.Refresh(ctx, stale.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("deleted account refresh: err = %v", err)
	}
	for name, id := range map[string]int64{"verified": verified.UserID, "fresh": fresh.UserID} {
		if _, err := svc.GetAccount(ctx, id); err != nil {
			t.Errorf("%s account deleted: %v", name, err)
		}
	}
	// email 可重新註冊
	if _, err := svc.Register(ctx, "stale@example.com", "correct horse"); err != nil {
		t.Errorf("re-register freed email: %v", err)
	}

	var payload []byte
	if err := svc.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.UserDeleted'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var ev eventsv1.UserDeleted
	_ = proto.Unmarshal(payload, &ev)
	if ev.GetUserId() != stale.UserID || ev.GetReason() != eventsv1.UserDeletedReason_USER_DELETED_REASON_UNVERIFIED_EXPIRED {
		t.Errorf("event = %v", &ev)
	}
}

func TestDeleteExpiredUnverifiedBatches(t *testing.T) {
	svc, _, now := newResetService(t)
	svc.WithMailer(nil) // 加快建立
	ctx := context.Background()
	for i := range cleanupBatchSize + 5 {
		if _, err := svc.Register(ctx, "bulk"+strconv.Itoa(i)+"@example.com", "correct horse"); err != nil {
			t.Fatal(err)
		}
	}
	*now = now.Add(8 * 24 * time.Hour)
	n, err := svc.DeleteExpiredUnverified(ctx, 7*24*time.Hour)
	if err != nil || n != cleanupBatchSize+5 {
		t.Fatalf("deleted %d, %v; want %d", n, err, cleanupBatchSize+5)
	}
}
