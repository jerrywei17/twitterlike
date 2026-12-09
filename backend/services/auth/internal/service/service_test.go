package service

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/password"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/token"
	"github.com/jerrywei17/twitterlike/backend/services/auth/migrations"
)

// 測試用低成本參數，避免拖慢測試。
var fastParams = password.Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func newTestService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	_, priv, _ := ed25519.GenerateKey(nil)
	iss, err := token.NewIssuer(token.IssuerConfig{
		Signing: token.Key{ID: "test", PrivateKey: priv},
		Issuer:  "twitterlike-auth", Audience: "twitterlike", TTL: 15 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newService(pool, ids, iss, 30*24*time.Hour, fastParams)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	svc.now = func() time.Time { return now }
	return svc, &now
}

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"  Alice@Example.COM ", "alice@example.com", true},
		{"a.b+tag@sub.example.tw", "a.b+tag@sub.example.tw", true},
		{"", "", false},
		{"no-at-sign", "", false},
		{"a@localhost", "", false},
		{"Alice <alice@example.com>", "", false},
		{strings.Repeat("a", 250) + "@x.co", "", false},
	}
	for _, tt := range tests {
		got, err := normalizeEmail(tt.in)
		if tt.ok != (err == nil) || got != tt.want {
			t.Errorf("normalizeEmail(%q) = %q, %v", tt.in, got, err)
		}
	}
}

func TestAuthFlow(t *testing.T) {
	svc, now := newTestService(t)
	ctx := context.Background()

	reg, err := svc.Register(ctx, "Alice@Example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if reg.UserID == 0 || reg.AccessToken == "" || reg.RefreshToken == "" {
		t.Fatalf("register returned %+v", reg)
	}

	t.Run("register emits UserRegistered", func(t *testing.T) {
		var eventType string
		var payload []byte
		err := svc.pool.QueryRow(ctx, `SELECT event_type, payload FROM outbox`).Scan(&eventType, &payload)
		if err != nil {
			t.Fatal(err)
		}
		var ev eventsv1.UserRegistered
		if err := proto.Unmarshal(payload, &ev); err != nil {
			t.Fatal(err)
		}
		if eventType != "twitterlike.events.v1.UserRegistered" || ev.GetUserId() != reg.UserID {
			t.Errorf("event %s %v", eventType, &ev)
		}
	})

	t.Run("duplicate email (case-insensitive)", func(t *testing.T) {
		if _, err := svc.Register(ctx, "alice@example.COM", "another password"); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("weak password", func(t *testing.T) {
		if _, err := svc.Register(ctx, "bob@example.com", "short"); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v, want ErrInvalidArgument", err)
		}
	})

	t.Run("login", func(t *testing.T) {
		got, err := svc.Login(ctx, "alice@example.com", "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		if got.UserID != reg.UserID {
			t.Errorf("user id = %d, want %d", got.UserID, reg.UserID)
		}
		for _, c := range []struct{ email, pw string }{
			{"alice@example.com", "wrong password"},
			{"nobody@example.com", "correct horse"},
			{"not-an-email", "correct horse"},
		} {
			if _, err := svc.Login(ctx, c.email, c.pw); !errors.Is(err, ErrInvalidCredentials) {
				t.Errorf("Login(%q, %q) err = %v, want ErrInvalidCredentials", c.email, c.pw, err)
			}
		}
	})

	t.Run("refresh rotates token", func(t *testing.T) {
		login, _ := svc.Login(ctx, "alice@example.com", "correct horse")
		next, err := svc.Refresh(ctx, login.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		if next.RefreshToken == login.RefreshToken || next.UserID != reg.UserID {
			t.Fatalf("refresh returned %+v", next)
		}
		if _, err := svc.Refresh(ctx, next.RefreshToken); err != nil {
			t.Fatalf("refresh with newest token: %v", err)
		}
	})

	t.Run("reuse of rotated token revokes whole family", func(t *testing.T) {
		login, _ := svc.Login(ctx, "alice@example.com", "correct horse")
		next, err := svc.Refresh(ctx, login.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		// 攻擊者重用舊 token
		if _, err := svc.Refresh(ctx, login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("reuse err = %v, want ErrInvalidRefreshToken", err)
		}
		// 合法使用者手上的最新 token 也一併失效
		if _, err := svc.Refresh(ctx, next.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("family token err = %v, want ErrInvalidRefreshToken", err)
		}
		// 其他登入（不同 family）不受影響
		if _, err := svc.Refresh(ctx, reg.RefreshToken); err != nil {
			t.Fatalf("other family affected: %v", err)
		}
	})

	t.Run("logout revokes family and is idempotent", func(t *testing.T) {
		login, _ := svc.Login(ctx, "alice@example.com", "correct horse")
		if err := svc.Logout(ctx, login.RefreshToken); err != nil {
			t.Fatal(err)
		}
		if err := svc.Logout(ctx, login.RefreshToken); err != nil {
			t.Fatalf("second logout: %v", err)
		}
		if err := svc.Logout(ctx, "garbage"); err != nil {
			t.Fatalf("logout garbage: %v", err)
		}
		if _, err := svc.Refresh(ctx, login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("err = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("expired refresh token rejected and cleaned up", func(t *testing.T) {
		login, _ := svc.Login(ctx, "alice@example.com", "correct horse")
		*now = now.Add(31 * 24 * time.Hour)
		if _, err := svc.Refresh(ctx, login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("err = %v, want ErrInvalidRefreshToken", err)
		}
		n, err := svc.DeleteExpired(ctx)
		if err != nil || n == 0 {
			t.Fatalf("DeleteExpired = %d, %v", n, err)
		}
	})

	t.Run("unknown refresh token", func(t *testing.T) {
		if _, err := svc.Refresh(ctx, "nope"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Fatalf("err = %v", err)
		}
	})
}
