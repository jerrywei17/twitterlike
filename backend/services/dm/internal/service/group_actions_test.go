package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
)

// newGroup 建立 1（管理員）、2、3 的群組。
func newGroup(t *testing.T, svc *Service, g *fakeGraph) int64 {
	t.Helper()
	follow(g, 1, 2, 3)
	grp, err := svc.CreateGroup(context.Background(), 1, []int64{2, 3}, "")
	if err != nil {
		t.Fatal(err)
	}
	return grp.ID
}

func outboxEvents[T proto.Message](t *testing.T, pool *pgxpool.Pool, newT func() T) []T {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT payload FROM outbox WHERE event_type = $1 ORDER BY id`, string(proto.MessageName(newT())))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		ev := newT()
		if err := proto.Unmarshal(b, ev); err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

func messageIDs(msgs []Message) []int64 {
	var out []int64
	for _, m := range msgs {
		out = append(out, m.ID)
	}
	return out
}

func TestGroupUnsend(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	media := &fakeMedia{}
	svc.WithMedia(media)
	media.add(1, 2, mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY, time.Now())
	gid := newGroup(t, svc, g)

	m, err := svc.SendGroup(ctx, 2, gid, "說錯了", []MediaInput{{MediaID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if until := UnsendableUntil(m, 2); !until.Equal(m.CreatedAt.Add(UnsendWindow)) {
		t.Errorf("unsendable until = %v", until)
	}
	// 系統訊息、別人的訊息不能收回；不是成員看不到
	mp, _ := svc.GroupMessages(ctx, 1, gid, 0, "")
	created := mp.Messages[len(mp.Messages)-1]
	if !UnsendableUntil(created, 1).IsZero() {
		t.Errorf("system message unsendable")
	}
	if _, err := svc.UnsendGroup(ctx, 1, gid, created.ID); !errors.Is(err, ErrNotSender) {
		t.Errorf("system message: %v", err)
	}
	if _, err := svc.UnsendGroup(ctx, 1, gid, m.ID); !errors.Is(err, ErrNotSender) {
		t.Errorf("other's message: %v", err)
	}
	if _, err := svc.UnsendGroup(ctx, 9, gid, m.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("non-member: %v", err)
	}

	for range 2 { // 已收回時視為成功
		u, err := svc.UnsendGroup(ctx, 2, gid, m.ID)
		if err != nil || u.UnsentAt.IsZero() || u.Text != "" || u.GroupID != gid {
			t.Fatalf("unsend = %+v, %v", u, err)
		}
	}
	// 所有成員都看到已收回，沒有文字與圖片，不算未讀
	for _, viewer := range []int64{1, 3} {
		mp, _ := svc.GroupMessages(ctx, viewer, gid, 0, "")
		if got := mp.Messages[0]; got.ID != m.ID || got.UnsentAt.IsZero() || got.Text != "" || len(got.Media) != 0 {
			t.Errorf("viewer %d sees %+v", viewer, got)
		}
		if n, _ := svc.UnreadConversations(ctx, viewer); n != 0 {
			t.Errorf("viewer %d unread = %d", viewer, n)
		}
	}
	// 所有成員的 change_version 前進
	var touched int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM group_members WHERE group_id = $1 AND changed_at IS NOT NULL`, gid).Scan(&touched)
	if touched != 3 {
		t.Errorf("touched members = %d", touched)
	}
	evs := outboxEvents(t, pool, func() *eventsv1.DirectMessageUnsent { return &eventsv1.DirectMessageUnsent{} })
	if len(evs) != 1 || evs[0].GetGroupId() != gid || evs[0].GetRecipientId() != 0 || evs[0].GetSenderId() != 2 ||
		!slices.Equal(evs[0].GetMediaIds(), []int64{1}) {
		t.Errorf("events = %v", evs)
	}

	old, _ := svc.SendGroup(ctx, 2, gid, "很久以前", nil)
	svc.now = func() time.Time { return time.Now().Add(UnsendWindow + time.Minute) }
	if _, err := svc.UnsendGroup(ctx, 2, gid, old.ID); !errors.Is(err, ErrUnsendWindowClosed) {
		t.Errorf("after window: %v", err)
	}
}

func TestGroupDeleteMessageAndConversation(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	gid := newGroup(t, svc, g)
	a, _ := svc.SendGroup(ctx, 2, gid, "a", nil)
	b, _ := svc.SendGroup(ctx, 2, gid, "b", nil)

	for range 2 { // 已刪除時視為成功
		if err := svc.DeleteGroupMessage(ctx, 3, gid, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.DeleteGroupMessage(ctx, 9, gid, b.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("non-member: %v", err)
	}
	if err := svc.DeleteGroupMessage(ctx, 3, gid, 12345); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("missing message: %v", err)
	}
	// 只有 3 看不到 b；列表顯示的最新一則是 a
	mp, _ := svc.GroupMessages(ctx, 3, gid, 0, "")
	if mp.Messages[0].ID != a.ID {
		t.Errorf("3 sees %v", messageIDs(mp.Messages))
	}
	if mp, _ := svc.GroupMessages(ctx, 1, gid, 0, ""); mp.Messages[0].ID != b.ID {
		t.Errorf("1 sees %v", messageIDs(mp.Messages))
	}
	if cp, _ := svc.Conversations(ctx, 3, false, 0, ""); cp.Conversations[0].LastMessage.ID != a.ID {
		t.Errorf("3's last message = %+v", cp.Conversations[0].LastMessage)
	}
	if _, err := svc.GetGroupMessage(ctx, 3, gid, b.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("get hidden: %v", err)
	}

	// 刪除對話：從 3 的列表消失、標示為已讀；仍是成員；其他人不受影響
	if err := svc.DeleteGroupConversation(ctx, 3, gid); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteGroupConversation(ctx, 9, gid); err != nil { // 不是成員
		t.Errorf("non-member: %v", err)
	}
	if cp, _ := svc.Conversations(ctx, 3, false, 0, ""); len(cp.Conversations) != 0 {
		t.Errorf("3's list = %+v", cp.Conversations)
	}
	if n, _ := svc.UnreadConversations(ctx, 3); n != 0 {
		t.Errorf("3 unread = %d", n)
	}
	if mp, err := svc.GroupMessages(ctx, 3, gid, 0, ""); err != nil || len(mp.Messages) != 0 {
		t.Errorf("3's messages = %v, %v", messageIDs(mp.Messages), err)
	}
	if cp, _ := svc.Conversations(ctx, 1, false, 0, ""); len(cp.Conversations) != 1 {
		t.Errorf("1's list = %+v", cp.Conversations)
	}
	// 新訊息：重新出現，只看得到新的
	c, _ := svc.SendGroup(ctx, 1, gid, "c", nil)
	if cp, _ := svc.Conversations(ctx, 3, false, 0, ""); len(cp.Conversations) != 1 || cp.Conversations[0].Unread != 1 {
		t.Errorf("3's list after new message = %+v", cp.Conversations)
	}
	if mp, _ := svc.GroupMessages(ctx, 3, gid, 0, ""); !slices.Equal(messageIDs(mp.Messages), []int64{c.ID}) {
		t.Errorf("3's messages after new message = %v", messageIDs(mp.Messages))
	}
}

func TestGroupTyping(t *testing.T) {
	svc, g, pool := newTest(t)
	gid := newGroup(t, svc, g)
	l := NewListener(pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()
	waitListening(t, pool)
	states := make(chan InboxState, 20)
	go func() {
		_ = svc.WatchInbox(ctx, l, live.WatchConfig{}, 3, func(s InboxState) error { states <- s; return nil })
	}()
	waitFor := func(what string, ok func([]Typing) bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case s := <-states:
				if ok(s.Typing()) {
					return
				}
			case <-deadline:
				t.Fatalf("timeout waiting for %s", what)
			}
		}
	}
	waitFor("initial", func([]Typing) bool { return true })

	if err := svc.SetGroupTyping(ctx, 9, gid, true); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("non-member: %v", err)
	}
	if err := svc.SetGroupTyping(ctx, 1, gid, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetGroupTyping(ctx, 2, gid, true); err != nil {
		t.Fatal(err)
	}
	waitFor("typing", func(ty []Typing) bool {
		return len(ty) == 2 && ty[0].GroupID == gid && ty[0].UserID == 1 && ty[1].UserID == 2 && ty[0].Expires.After(time.Now())
	})
	// 自己輸入不會出現在自己的列表
	if err := svc.SetGroupTyping(ctx, 3, gid, true); err != nil {
		t.Fatal(err)
	}
	// 傳送、明確停止、退出時清除
	if _, err := svc.SendGroup(ctx, 1, gid, "hi", nil); err != nil {
		t.Fatal(err)
	}
	waitFor("after send", func(ty []Typing) bool { return len(ty) == 1 && ty[0].UserID == 2 })
	if err := svc.SetGroupTyping(ctx, 2, gid, false); err != nil {
		t.Fatal(err)
	}
	waitFor("stopped", func(ty []Typing) bool { return len(ty) == 0 })
	if err := svc.SetGroupTyping(ctx, 2, gid, true); err != nil {
		t.Fatal(err)
	}
	waitFor("typing again", func(ty []Typing) bool { return len(ty) == 1 })
	if err := svc.LeaveGroup(ctx, 2, gid); err != nil {
		t.Fatal(err)
	}
	waitFor("left", func(ty []Typing) bool { return len(ty) == 0 })
}

func TestGroupSuspendedMember(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	gid := newGroup(t, svc, g)
	a, _ := svc.SendGroup(ctx, 1, gid, "a", nil)
	b, _ := svc.SendGroup(ctx, 2, gid, "b", nil)

	if err := svc.SetSuspended(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSuspended(ctx, 2, true); err != nil { // 冪等
		t.Fatal(err)
	}
	// 3：2 的訊息不見了，最新一則是 a，未讀只算 a；系統訊息照常
	mp, _ := svc.GroupMessages(ctx, 3, gid, 0, "")
	if mp.Messages[0].ID != a.ID || slices.Contains(messageIDs(mp.Messages), b.ID) || len(eventTypes(mp.Messages)) != 1 {
		t.Errorf("3 sees %v", messageIDs(mp.Messages))
	}
	cp, _ := svc.Conversations(ctx, 3, false, 0, "")
	if cp.Conversations[0].LastMessage.ID != a.ID || cp.Conversations[0].Unread != 1 {
		t.Errorf("3's conversation = %+v", cp.Conversations[0])
	}
	if _, err := svc.GetGroupMessage(ctx, 3, gid, b.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("get suspended sender's message: %v", err)
	}
	if err := svc.MarkGroupRead(ctx, 3, gid, a.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.UnreadConversations(ctx, 3); n != 0 {
		t.Errorf("unread with only suspended sender's message = %d", n)
	}

	// 解除停權後恢復
	if err := svc.SetSuspended(ctx, 2, false); err != nil {
		t.Fatal(err)
	}
	if mp, _ := svc.GroupMessages(ctx, 3, gid, 0, ""); mp.Messages[0].ID != b.ID {
		t.Errorf("after unsuspend 3 sees %v", messageIDs(mp.Messages))
	}
	if n, _ := svc.UnreadConversations(ctx, 3); n != 1 {
		t.Errorf("unread after unsuspend = %d", n)
	}
}

func TestGroupDeleteUser(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	gid := newGroup(t, svc, g)
	follow(g, 1, 4)
	// 1 與 4 的另一個群組，4 之後離開：1 刪除帳號時這個群組最後一位成員離開
	solo, err := svc.CreateGroup(ctx, 1, []int64{2, 4}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.LeaveGroup(ctx, 2, solo.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.LeaveGroup(ctx, 4, solo.ID); err != nil {
		t.Fatal(err)
	}
	keep, _ := svc.SendGroup(ctx, 2, gid, "留下", nil)
	gone, _ := svc.SendGroup(ctx, 1, gid, "會被刪除", nil)
	if err := svc.SetGroupTyping(ctx, 1, gid, true); err != nil {
		t.Fatal(err)
	}

	for range 2 { // 冪等
		if err := svc.DeleteUser(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	grp, err := svc.GetGroup(ctx, 2, gid)
	if err != nil {
		t.Fatal(err)
	}
	// 1 不再是成員；最早加入的 2 成為管理員
	if len(grp.Members) != 2 || grp.Members[0].UserID != 2 || !grp.Members[0].Admin {
		t.Errorf("members = %+v", grp.Members)
	}
	mp, _ := svc.GroupMessages(ctx, 2, gid, 0, "")
	ids := messageIDs(mp.Messages)
	if slices.Contains(ids, gone.ID) || !slices.Contains(ids, keep.ID) {
		t.Errorf("messages = %v", ids)
	}
	// 不產生「退出」的系統訊息（只有自動指定管理員）
	if types := eventTypes(mp.Messages); !slices.Equal(types, []dmv1.GroupEventType{
		dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_GRANTED, dmv1.GroupEventType_GROUP_EVENT_TYPE_CREATED,
	}) {
		t.Errorf("events = %v", types)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM group_typing WHERE user_id = 1`).Scan(&n)
	if n != 0 {
		t.Errorf("typing rows left = %d", n)
	}
	// 只剩 1 的群組刪除，並發出 DirectMessageGroupDeleted
	if _, err := svc.GetGroup(ctx, 1, solo.ID); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("solo group: %v", err)
	}
	evs := outboxEvents(t, pool, func() *eventsv1.DirectMessageGroupDeleted { return &eventsv1.DirectMessageGroupDeleted{} })
	if len(evs) != 1 || evs[0].GetGroupId() != solo.ID {
		t.Errorf("group deleted events = %v", evs)
	}
	if _, err := svc.SendGroup(ctx, 1, gid, "x", nil); !errors.Is(err, ErrGroupNotFound) && !errors.Is(err, ErrUserDeleted) {
		t.Errorf("deleted user sends: %v", err)
	}
}
