package suspension

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
)

func TestSuspensionEvents(t *testing.T) {
	ctx := context.Background()
	rdb := redistest.New(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	s := NewStore(rdb, 15*time.Minute)
	s.now = func() time.Time { return now }
	handle := func(ev proto.Message) {
		t.Helper()
		payload, err := proto.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		typ := string(proto.MessageName(ev))
		if err := Handlers(s)[typ](ctx, consumer.Event{Type: typ, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	suspended := func(id int64) bool {
		t.Helper()
		ok, err := s.IsSuspended(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	handle(&eventsv1.AccountSuspended{UserId: 1, CreateTime: timestamppb.New(now.Add(-time.Minute))})
	if !suspended(1) || suspended(2) {
		t.Fatalf("suspended(1) = %v, suspended(2) = %v; want true, false", suspended(1), suspended(2))
	}
	// 記錄保留到停權時間＋token 效期＋時鐘誤差
	if ttl := rdb.TTL(ctx, key(1)).Val(); ttl <= 14*time.Minute || ttl > 15*time.Minute {
		t.Errorf("ttl = %v, want (14m, 15m]", ttl)
	}

	handle(&eventsv1.AccountUnsuspended{UserId: 1, CreateTime: timestamppb.New(now)})
	if suspended(1) {
		t.Error("still suspended after AccountUnsuspended")
	}

	// 重播的舊事件：停權前的 token 早已過期，不記錄
	handle(&eventsv1.AccountSuspended{UserId: 3, CreateTime: timestamppb.New(now.Add(-time.Hour))})
	if suspended(3) {
		t.Error("old AccountSuspended should not be recorded")
	}

	// 無法解碼：永久錯誤（略過，不重試）
	typ := string(proto.MessageName(&eventsv1.AccountSuspended{}))
	if err := Handlers(s)[typ](ctx, consumer.Event{Type: typ, Payload: []byte{0xff}}); err == nil {
		t.Error("want error for bad payload")
	}
}
