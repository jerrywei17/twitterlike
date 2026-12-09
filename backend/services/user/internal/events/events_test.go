package events

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/user/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/user/migrations"
)

// ids 產生測試中 outbox 事件的 ID。
var ids, _ = idgen.New(1)

func ev(t *testing.T, id int64, m proto.Message) consumer.Event {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return consumer.Event{ID: id, Type: string(proto.MessageName(m)), Payload: b}
}

func TestEventHandlers(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	svc := service.New(pool, ids)
	hs := Handlers(pool, svc)
	ctx := context.Background()
	handle := func(e consumer.Event) error { return hs[e.Type](ctx, e) }
	created := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

	reg := &eventsv1.UserRegistered{
		EventId: 1, UserId: 100, CreateTime: timestamppb.New(created),
		DisplayName: "  Alice\x07 " + strings.Repeat("長", 60), AvatarUrl: "https://lh3.googleusercontent.com/a.png",
	}

	t.Run("registered creates profile", func(t *testing.T) {
		if err := handle(ev(t, 1, reg)); err != nil {
			t.Fatal(err)
		}
		p, err := svc.Get(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^user_[a-z0-9]{8}$`).MatchString(p.Handle) {
			t.Errorf("handle = %q", p.Handle)
		}
		if strings.ContainsRune(p.DisplayName, '\x07') || len([]rune(p.DisplayName)) != service.MaxDisplayNameLen {
			t.Errorf("display name not sanitized: %q (%d runes)", p.DisplayName, len([]rune(p.DisplayName)))
		}
		if p.AvatarUrl != reg.AvatarUrl || !p.CreatedAt.Equal(created) {
			t.Errorf("profile = %+v", p)
		}
	})

	t.Run("redelivery is a no-op", func(t *testing.T) {
		before, _ := svc.Get(ctx, 100)
		if _, err := svc.UpdateProfile(ctx, 100, ptr("Changed"), nil); err != nil {
			t.Fatal(err)
		}
		if err := handle(ev(t, 1, reg)); err != nil { // 同一事件重送
			t.Fatal(err)
		}
		if err := handle(ev(t, 99, reg)); err != nil { // 不同事件 ID、同一使用者
			t.Fatal(err)
		}
		after, _ := svc.Get(ctx, 100)
		if after.Handle != before.Handle || after.DisplayName != "Changed" {
			t.Errorf("profile overwritten: %+v", after)
		}
	})

	t.Run("protection changed", func(t *testing.T) {
		for i, protected := range []bool{true, false, true} {
			id := int64(10 + i)
			if err := handle(ev(t, id, &eventsv1.UserProtectionChanged{EventId: id, UserId: 100, Protected: protected})); err != nil {
				t.Fatal(err)
			}
			if p, _ := svc.Get(ctx, 100); p.Protected != protected {
				t.Fatalf("step %d: protected = %v", i, p.Protected)
			}
		}
		// 不存在的使用者：不動作
		if err := handle(ev(t, 20, &eventsv1.UserProtectionChanged{EventId: 20, UserId: 999, Protected: true})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("suspended", func(t *testing.T) {
		if err := handle(ev(t, 30, &eventsv1.AccountSuspended{EventId: 30, UserId: 100})); err != nil {
			t.Fatal(err)
		}
		if p, _ := svc.Get(ctx, 100); !p.Suspended {
			t.Fatal("suspended = false")
		}
		if err := handle(ev(t, 31, &eventsv1.AccountUnsuspended{EventId: 31, UserId: 100})); err != nil {
			t.Fatal(err)
		}
		if p, _ := svc.Get(ctx, 100); p.Suspended {
			t.Fatal("suspended = true after unsuspend")
		}
	})

	t.Run("non-https avatar ignored, missing create_time defaults to now", func(t *testing.T) {
		if err := handle(ev(t, 2, &eventsv1.UserRegistered{EventId: 2, UserId: 101, AvatarUrl: "http://evil/x.png"})); err != nil {
			t.Fatal(err)
		}
		p, _ := svc.Get(ctx, 101)
		if p.AvatarUrl != "" || time.Since(p.CreatedAt) > time.Minute {
			t.Errorf("profile = %+v", p)
		}
	})

	t.Run("deleted removes profile, idempotent", func(t *testing.T) {
		del := &eventsv1.UserDeleted{EventId: 3, UserId: 101}
		for range 2 {
			if err := handle(ev(t, 3, del)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.Get(ctx, 101); !errors.Is(err, service.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("undecodable payload is permanent", func(t *testing.T) {
		bad := consumer.Event{ID: 4, Type: "twitterlike.events.v1.UserRegistered", Payload: []byte{0xff, 0xff}}
		if err := handle(bad); err == nil || !strings.Contains(err.Error(), "permanent") {
			t.Fatalf("err = %v, want permanent", err)
		}
	})
}

func TestHandleCollisionRetries(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	svc := service.New(pool, ids)
	hs := Handlers(pool, svc)
	ctx := context.Background()

	if err := hs["twitterlike.events.v1.UserRegistered"](ctx, ev(t, 1, &eventsv1.UserRegistered{UserId: 1})); err != nil {
		t.Fatal(err)
	}
	p1, _ := svc.Get(ctx, 1)

	// 讓下一個隨機 handle 撞名
	restore := service.SetRandHandleForTest(svc, func() string { return strings.ToUpper(p1.Handle) })
	e := ev(t, 2, &eventsv1.UserRegistered{UserId: 2})
	if err := hs[e.Type](ctx, e); err == nil {
		t.Fatal("expected collision error")
	}
	restore()
	// 消費端重試同一個事件：inbox 沒有記錄失敗的那次，因此會重新處理並成功
	if err := hs[e.Type](ctx, e); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, err := svc.Get(ctx, 2); err != nil {
		t.Fatal(err)
	}
}

func ptr(s string) *string { return &s }
