package service

import (
	"context"
	"strconv"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoregistry"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
)

type outboxEvent struct {
	key int64
	msg proto.Message
}

// eventsSince 回傳 outbox 中第 from 筆之後的事件（已解碼）。
func eventsSince(t *testing.T, svc *Service, from int) []outboxEvent {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(), `SELECT key, event_type, payload FROM outbox ORDER BY id OFFSET $1`, from)
	if err != nil {
		t.Fatal(err)
	}
	var out []outboxEvent
	for rows.Next() {
		var key []byte
		var typ string
		var payload []byte
		if err := rows.Scan(&key, &typ, &payload); err != nil {
			t.Fatal(err)
		}
		mt, err := protoregistry.GlobalTypes.FindMessageByURL(typ)
		if err != nil {
			t.Fatal(err)
		}
		m := mt.New().Interface()
		if err := proto.Unmarshal(payload, m); err != nil {
			t.Fatal(err)
		}
		k, _ := strconv.ParseInt(string(key), 10, 64)
		out = append(out, outboxEvent{k, m})
	}
	return out
}

func outboxCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// step 執行 fn，並回傳它新增的事件。
func step(t *testing.T, svc *Service, fn func() error) []outboxEvent {
	t.Helper()
	before := outboxCount(t, svc)
	if err := fn(); err != nil {
		t.Fatal(err)
	}
	return eventsSince(t, svc, before)
}

func one[T proto.Message](t *testing.T, evs []outboxEvent, key int64) T {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("events = %v, want exactly one", evs)
	}
	m, ok := evs[0].msg.(T)
	if !ok {
		t.Fatalf("event = %T, want %T", evs[0].msg, *new(T))
	}
	if evs[0].key != key {
		t.Errorf("%T key = %d, want %d", m, evs[0].key, key)
	}
	return m
}

func TestFollowRequestEvents(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3)
	if err := svc.UpdatePrivacy(ctx, 2, true); err != nil {
		t.Fatal(err)
	}

	// 送出請求（重送不再發出）→ 取消
	ev := one[*eventsv1.FollowRequested](t, step(t, svc, func() error { return svc.Follow(ctx, 1, 2) }), 1)
	if ev.GetRequesterId() != 1 || ev.GetTargetId() != 2 {
		t.Errorf("requested = %v", ev)
	}
	if evs := step(t, svc, func() error { return svc.Follow(ctx, 1, 2) }); len(evs) != 0 {
		t.Errorf("repeat request events = %v", evs)
	}
	one[*eventsv1.FollowRequestRemoved](t, step(t, svc, func() error { return svc.Unfollow(ctx, 1, 2) }), 1)

	// 拒絕：key 仍是請求者；沒有請求時不發出
	step(t, svc, func() error { return svc.Follow(ctx, 1, 2) })
	rm := one[*eventsv1.FollowRequestRemoved](t, step(t, svc, func() error { return svc.DeclineFollowRequest(ctx, 2, 1) }), 1)
	if rm.GetRequesterId() != 1 || rm.GetTargetId() != 2 {
		t.Errorf("removed = %v", rm)
	}
	if evs := step(t, svc, func() error { return svc.DeclineFollowRequest(ctx, 2, 1) }); len(evs) != 0 {
		t.Errorf("decline without request events = %v", evs)
	}

	// 核准：UserFollowed from_request
	step(t, svc, func() error { return svc.Follow(ctx, 3, 2) })
	f := one[*eventsv1.UserFollowed](t, step(t, svc, func() error { return svc.AcceptFollowRequest(ctx, 2, 3) }), 3)
	if !f.GetFromRequest() || f.GetFollowerId() != 3 || f.GetFolloweeId() != 2 {
		t.Errorf("accepted = %v", f)
	}

	// 改為公開：自動核准的也是 from_request；一般追蹤則不是
	step(t, svc, func() error { return svc.Follow(ctx, 1, 2) })
	var auto *eventsv1.UserFollowed
	for _, e := range step(t, svc, func() error { return svc.UpdatePrivacy(ctx, 2, false) }) {
		if m, ok := e.msg.(*eventsv1.UserFollowed); ok {
			auto = m
		}
	}
	if auto == nil || !auto.GetFromRequest() || auto.GetFollowerId() != 1 {
		t.Errorf("auto accepted = %v", auto)
	}
	if f := one[*eventsv1.UserFollowed](t, step(t, svc, func() error { return svc.Follow(ctx, 3, 1) }), 3); f.GetFromRequest() {
		t.Errorf("plain follow from_request = true")
	}
}

func TestListEvents(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	l, err := svc.CreateList(ctx, 1, "friends", "", false)
	if err != nil {
		t.Fatal(err)
	}

	added := one[*eventsv1.ListMemberAdded](t, step(t, svc, func() error { return svc.AddListMember(ctx, 1, l.ID, 2) }), 1)
	if added.GetListId() != l.ID || added.GetOwnerId() != 1 || added.GetUserId() != 2 || added.GetPrivate() {
		t.Errorf("added = %v", added)
	}
	if evs := step(t, svc, func() error { return svc.AddListMember(ctx, 1, l.ID, 2) }); len(evs) != 0 {
		t.Errorf("re-add events = %v", evs)
	}
	removed := one[*eventsv1.ListMemberRemoved](t, step(t, svc, func() error { return svc.RemoveListMember(ctx, 1, l.ID, 2) }), 1)
	if removed.GetListId() != l.ID || removed.GetUserId() != 2 {
		t.Errorf("removed = %v", removed)
	}
	if evs := step(t, svc, func() error { return svc.RemoveListMember(ctx, 1, l.ID, 2) }); len(evs) != 0 {
		t.Errorf("re-remove events = %v", evs)
	}

	update := func(u ListUpdate) func() error {
		return func() error { _, err := svc.UpdateList(ctx, 1, l.ID, u); return err }
	}
	yes, name := true, "close friends"
	pc := one[*eventsv1.ListPrivacyChanged](t, step(t, svc, update(ListUpdate{Private: &yes})), 1)
	if !pc.GetPrivate() || pc.GetListId() != l.ID {
		t.Errorf("privacy changed = %v", pc)
	}
	if evs := step(t, svc, update(ListUpdate{Private: &yes, Name: &name})); len(evs) != 0 {
		t.Errorf("unchanged privacy events = %v", evs)
	}
	// 私人列表的加入也發出（private = true），由消費端決定
	if a := one[*eventsv1.ListMemberAdded](t, step(t, svc, func() error { return svc.AddListMember(ctx, 1, l.ID, 2) }), 1); !a.GetPrivate() {
		t.Errorf("private add = %v", a)
	}

	// BatchGetLists 含私人列表，略過不存在的
	got, err := svc.BatchGetLists(ctx, []int64{l.ID, 999})
	if err != nil || len(got) != 1 || got[0].ID != l.ID || !got[0].Private || got[0].MemberCount != 1 || got[0].Name != name {
		t.Errorf("batch get = %+v, %v", got, err)
	}
	if _, err := svc.BatchGetLists(ctx, make([]int64, MaxBatchGetLists+1)); err == nil {
		t.Error("batch get over limit: want error")
	}

	del := one[*eventsv1.ListDeleted](t, step(t, svc, func() error { return svc.DeleteList(ctx, 1, l.ID) }), 1)
	if del.GetListId() != l.ID {
		t.Errorf("deleted = %v", del)
	}
}
