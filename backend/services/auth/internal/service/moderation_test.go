package service

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func adminClaim(t *testing.T, access string) bool {
	t.Helper()
	var c struct {
		jwt.RegisteredClaims
		Admin bool `json:"admin"`
	}
	if _, _, err := jwt.NewParser().ParseUnverified(access, &c); err != nil {
		t.Fatal(err)
	}
	return c.Admin
}

func TestAdmin(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "boss@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if adminClaim(t, reg.AccessToken) {
		t.Fatal("new account is admin")
	}
	if err := SetAdmin(ctx, svc.pool, "nobody@example.com", true); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("unknown email: err = %v", err)
	}
	if err := SetAdmin(ctx, svc.pool, " Boss@Example.com ", true); err != nil {
		t.Fatal(err)
	}
	tok, err := svc.Refresh(ctx, reg.RefreshToken)
	if err != nil || !adminClaim(t, tok.AccessToken) {
		t.Fatalf("refresh after grant: admin = %v, %v", err == nil && adminClaim(t, tok.AccessToken), err)
	}
	if a, _ := svc.GetAccount(ctx, reg.UserID); !a.Admin {
		t.Error("GetAccount admin = false")
	}
}

func TestSuspend(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "bad@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Suspend(ctx, 999); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	for range 2 { // 冪等：只發一次事件
		if err := svc.Suspend(ctx, reg.UserID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Refresh(ctx, reg.RefreshToken); err == nil {
		t.Error("refresh token still works after suspension")
	}
	if _, err := svc.Login(ctx, "bad@example.com", "correct horse"); !errors.Is(err, ErrAccountSuspended) {
		t.Errorf("login suspended: err = %v", err)
	}
	// 密碼錯誤時不透露停權
	if _, err := svc.Login(ctx, "bad@example.com", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password: err = %v", err)
	}
	if err := svc.Unsuspend(ctx, reg.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "bad@example.com", "correct horse"); err != nil {
		t.Errorf("login after unsuspend: err = %v", err)
	}
	rows, _ := svc.pool.Query(ctx, `SELECT event_type FROM outbox WHERE event_type LIKE 'twitterlike.events.v1.Account%' ORDER BY id`)
	var types []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		types = append(types, s)
	}
	if len(types) != 2 || types[0] != "twitterlike.events.v1.AccountSuspended" || types[1] != "twitterlike.events.v1.AccountUnsuspended" {
		t.Errorf("events = %v", types)
	}
}
