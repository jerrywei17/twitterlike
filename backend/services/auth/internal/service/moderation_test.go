package service

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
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

// suspendedEvents 回傳 outbox 中的 AccountSuspended：(outbox id, payload)，依 id 排序。
func suspendedEvents(t *testing.T, svc *Service) []*eventsv1.AccountSuspended {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(),
		`SELECT id, payload FROM outbox WHERE event_type = 'twitterlike.events.v1.AccountSuspended' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*eventsv1.AccountSuspended
	for rows.Next() {
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			t.Fatal(err)
		}
		var ev eventsv1.AccountSuspended
		if err := proto.Unmarshal(payload, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.GetEventId() != id {
			t.Errorf("event_id = %d, outbox id = %d", ev.GetEventId(), id)
		}
		out = append(out, &ev)
	}
	return out
}

func TestRepublishSuspensions(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	var users []int64
	for _, e := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		reg, err := svc.Register(ctx, e, "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		users = append(users, reg.UserID)
	}
	for _, u := range users[:2] {
		if err := svc.Suspend(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Unsuspend(ctx, users[1]); err != nil {
		t.Fatal(err)
	}
	before := suspendedEvents(t, svc)
	if len(before) != 2 {
		t.Fatalf("suspend events = %d, want 2", len(before))
	}

	ids, _ := idgen.New(idgen.MaxNode)
	n, err := RepublishSuspensions(ctx, svc.pool, ids)
	if err != nil || n != 1 {
		t.Fatalf("RepublishSuspensions = %d, %v; want 1", n, err)
	}
	after := suspendedEvents(t, svc)
	if len(after) != 3 {
		t.Fatalf("suspend events = %d, want 3", len(after))
	}
	// 只有仍在停權中的 users[0]，時間是原本的停權時間
	got := after[2]
	if got.GetUserId() != users[0] || !got.GetCreateTime().AsTime().Equal(before[0].GetCreateTime().AsTime()) {
		t.Errorf("republished = %v, want user %d at %v", got, users[0], before[0].GetCreateTime().AsTime())
	}
}
