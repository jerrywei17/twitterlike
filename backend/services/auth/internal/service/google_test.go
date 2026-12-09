package service

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/google"
)

// fakeGoogle 把 token 字串直接對應到 claims。
type fakeGoogle map[string]google.Claims

func (f fakeGoogle) Verify(_ context.Context, tok string) (google.Claims, error) {
	c, ok := f[tok]
	if !ok {
		return google.Claims{}, errors.New("bad signature")
	}
	return c, nil
}

func gClaims(sub, email string) google.Claims {
	return google.Claims{Subject: sub, Email: email, EmailVerified: true, Name: "Name " + sub, Picture: "https://img/" + sub}
}

func TestGoogleNotConfigured(t *testing.T) {
	svc, _ := newTestService(t)
	if _, _, err := svc.SignInWithGoogle(context.Background(), "tok", ""); !errors.Is(err, ErrProviderNotConfigured) {
		t.Fatalf("err = %v, want ErrProviderNotConfigured", err)
	}
}

func TestSignInWithGoogle(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	unverified := gClaims("g-unverified", "u@gmail.com")
	unverified.EmailVerified = false
	withNonce := gClaims("g-nonce", "nonce@gmail.com")
	withNonce.Nonce = "n-123"
	svc.WithGoogle(fakeGoogle{
		"new":          gClaims("g-new", "New.User@Gmail.com"),
		"unverified":   unverified,
		"nonce":        withNonce,
		"pw-user":      gClaims("g-pw", "pw@example.com"),
		"verified-acc": gClaims("g-verified", "verified@example.com"),
		"other-g":      gClaims("g-other", "someone@gmail.com"),
	})

	t.Run("first sign-in creates account and emits event", func(t *testing.T) {
		got, newUser, err := svc.SignInWithGoogle(ctx, "new", "")
		if err != nil || !newUser || got.AccessToken == "" {
			t.Fatalf("got %+v, newUser=%v, err=%v", got, newUser, err)
		}
		var payload []byte
		if err := svc.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE key = $1`, []byte(strconv.FormatInt(got.UserID, 10))).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var ev eventsv1.UserRegistered
		_ = proto.Unmarshal(payload, &ev)
		if ev.GetUserId() != got.UserID || ev.GetDisplayName() != "Name g-new" || ev.GetAvatarUrl() != "https://img/g-new" {
			t.Errorf("event = %v", &ev)
		}

		again, newUser, err := svc.SignInWithGoogle(ctx, "new", "")
		if err != nil || newUser || again.UserID != got.UserID {
			t.Fatalf("second sign-in: user %d newUser=%v err=%v; want user %d", again.UserID, newUser, err, got.UserID)
		}
	})

	t.Run("google-only account cannot log in with password", func(t *testing.T) {
		if _, err := svc.Login(ctx, "new.user@gmail.com", "any password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("err = %v, want ErrInvalidCredentials", err)
		}
	})

	t.Run("invalid token", func(t *testing.T) {
		if _, _, err := svc.SignInWithGoogle(ctx, "forged", ""); !errors.Is(err, ErrInvalidIDToken) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("unverified google email rejected", func(t *testing.T) {
		if _, _, err := svc.SignInWithGoogle(ctx, "unverified", ""); !errors.Is(err, ErrProviderEmailNotVerified) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("nonce must match", func(t *testing.T) {
		for _, n := range []string{"", "wrong"} {
			if _, _, err := svc.SignInWithGoogle(ctx, "nonce", n); !errors.Is(err, ErrInvalidIDToken) {
				t.Errorf("nonce %q: err = %v, want ErrInvalidIDToken", n, err)
			}
		}
		if _, _, err := svc.SignInWithGoogle(ctx, "nonce", "n-123"); err != nil {
			t.Fatalf("matching nonce: %v", err)
		}
		// 客戶端帶了 nonce 但 token 內沒有 → 拒絕
		if _, _, err := svc.SignInWithGoogle(ctx, "new", "unexpected"); !errors.Is(err, ErrInvalidIDToken) {
			t.Errorf("nonce missing in token: err = %v", err)
		}
	})

	t.Run("unverified password account is not taken over; link then sign in", func(t *testing.T) {
		reg, err := svc.Register(ctx, "pw@example.com", "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.SignInWithGoogle(ctx, "pw-user", ""); !errors.Is(err, ErrAccountExistsUnverified) {
			t.Fatalf("err = %v, want ErrAccountExistsUnverified", err)
		}
		if _, _, err := svc.LinkGoogle(ctx, reg.UserID, "pw-user", ""); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.LinkGoogle(ctx, reg.UserID, "pw-user", ""); err != nil {
			t.Fatalf("relink same identity should be idempotent: %v", err)
		}
		got, newUser, err := svc.SignInWithGoogle(ctx, "pw-user", "")
		if err != nil || newUser || got.UserID != reg.UserID {
			t.Fatalf("after link: user %d newUser=%v err=%v; want %d", got.UserID, newUser, err, reg.UserID)
		}
		var verified bool
		_ = svc.pool.QueryRow(ctx, `SELECT email_verified FROM credentials WHERE user_id = $1`, reg.UserID).Scan(&verified)
		if !verified {
			t.Error("email not marked verified after linking google with same email")
		}
		// 密碼登入仍可用
		if _, err := svc.Login(ctx, "pw@example.com", "correct horse"); err != nil {
			t.Errorf("password login after link: %v", err)
		}
	})

	t.Run("verified local email auto-links", func(t *testing.T) {
		reg, err := svc.Register(ctx, "verified@example.com", "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		// 模擬日後的 email 驗證流程
		if _, err := svc.pool.Exec(ctx, `UPDATE credentials SET email_verified = true WHERE user_id = $1`, reg.UserID); err != nil {
			t.Fatal(err)
		}
		got, newUser, err := svc.SignInWithGoogle(ctx, "verified-acc", "")
		if err != nil || newUser || got.UserID != reg.UserID {
			t.Fatalf("user %d newUser=%v err=%v; want %d", got.UserID, newUser, err, reg.UserID)
		}
	})

	t.Run("unverified account cannot link google with a different email", func(t *testing.T) {
		u, _ := svc.Register(ctx, "squatter@example.com", "correct horse")
		if _, _, err := svc.LinkGoogle(ctx, u.UserID, "other-g", ""); !errors.Is(err, ErrLinkRequiresVerifiedEmail) {
			t.Fatalf("err = %v, want ErrLinkRequiresVerifiedEmail", err)
		}
	})

	t.Run("link conflicts", func(t *testing.T) {
		a, _ := svc.Register(ctx, "a@example.com", "correct horse")
		b, _ := svc.Register(ctx, "b@example.com", "correct horse")
		if _, err := svc.pool.Exec(ctx, `UPDATE credentials SET email_verified = true WHERE user_id = ANY($1)`, []int64{a.UserID, b.UserID}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.LinkGoogle(ctx, a.UserID, "other-g", ""); err != nil {
			t.Fatal(err)
		}
		// 同一個 Google 帳號綁到另一個使用者
		if _, _, err := svc.LinkGoogle(ctx, b.UserID, "other-g", ""); !errors.Is(err, ErrIdentityConflict) {
			t.Fatalf("err = %v, want ErrIdentityConflict", err)
		}
		// a 已綁 Google，再綁另一個 Google 帳號
		if _, _, err := svc.LinkGoogle(ctx, a.UserID, "new", ""); !errors.Is(err, ErrIdentityConflict) {
			t.Fatalf("err = %v, want ErrIdentityConflict", err)
		}
	})
}

func TestSignInWithGoogleConcurrentFirstLogin(t *testing.T) {
	svc, _ := newTestService(t)
	svc.WithGoogle(fakeGoogle{"race": gClaims("g-race", "race@gmail.com")})
	ctx := context.Background()

	const n = 8
	ids := make([]int64, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			t, _, err := svc.SignInWithGoogle(ctx, "race", "")
			ids[i], errs[i] = t.UserID, err
		})
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("got different user ids %v", ids)
		}
	}
	var accounts int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM credentials WHERE email = 'race@gmail.com'`).Scan(&accounts)
	if accounts != 1 {
		t.Fatalf("accounts = %d, want 1", accounts)
	}
}
