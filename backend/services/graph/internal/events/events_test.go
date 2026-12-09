package events

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/graph/migrations"
)

func ev(t *testing.T, id int64, m proto.Message) consumer.Event {
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return consumer.Event{ID: id, Type: string(proto.MessageName(m)), Payload: b}
}

func TestUserLifecycleEvents(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := service.New(pool, ids)
	hs := Handlers(pool, svc)
	ctx := context.Background()
	handle := func(e consumer.Event) {
		t.Helper()
		if err := hs[e.Type](ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	// 尚未收到註冊事件：無法追蹤
	if err := svc.Follow(ctx, 1, 2); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	handle(ev(t, 10, &eventsv1.UserRegistered{UserId: 2}))
	handle(ev(t, 10, &eventsv1.UserRegistered{UserId: 2})) // 重送
	if err := svc.Follow(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}

	handle(ev(t, 11, &eventsv1.UserDeleted{UserId: 2}))
	if _, err := svc.GetCounts(ctx, 2); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("deleted user still known: %v", err)
	}
	c, _ := svc.GetRelationships(ctx, 1, []int64{2})
	if c[0].Following {
		t.Error("follow edge not removed")
	}

	bad := consumer.Event{ID: 12, Type: "twitterlike.events.v1.UserDeleted", Payload: []byte{0xff}}
	if err := hs[bad.Type](ctx, bad); err == nil {
		t.Error("expected permanent error")
	}
}
