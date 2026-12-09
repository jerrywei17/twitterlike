package service

import (
	"context"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

func TestMutedConversations(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	g.set(&g.follows, 2, 1, true) // 1 可以直接傳給 2；3 傳給 2 是訊息請求

	l := NewListener(pool)
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = l.Run(lctx) }()
	waitListening(t, pool)
	states := make(chan InboxState, 20)
	go func() {
		_ = svc.WatchInbox(lctx, l, live.WatchConfig{}, 2, func(s InboxState) error { states <- s; return nil })
	}()
	// 等到符合條件的狀態（中間可能有多次更新）
	waitFor := func(what string, ok func(InboxState) bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case s := <-states:
				if ok(s) {
					return
				}
			case <-deadline:
				t.Fatalf("timeout waiting for %s", what)
			}
		}
	}

	if _, err := svc.Send(ctx, 1, 2, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, 3, 2, "請求", nil); err != nil {
		t.Fatal(err)
	}
	waitFor("unread and request", func(s InboxState) bool { return s.UnreadConversations == 1 && s.Requests == 1 })

	// 2 靜音 1 與 3：不計入未讀與請求數，串流隨之更新；對話仍在、標示已靜音
	for _, id := range []int64{1, 3} {
		if err := svc.SetMuted(ctx, 2, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.SetMuted(ctx, 2, 1, true); err != nil { // 重複事件
		t.Fatal(err)
	}
	waitFor("muted", func(s InboxState) bool { return s.UnreadConversations == 0 && s.Requests == 0 })
	if n, _ := svc.UnreadConversations(ctx, 2); n != 0 {
		t.Errorf("unread = %d", n)
	}
	p, err := svc.Conversations(ctx, 2, false, 0, "")
	if err != nil || len(p.Conversations) != 1 || !p.Conversations[0].Muted || p.Conversations[0].Unread != 1 {
		t.Fatalf("inbox = %+v, %v", p.Conversations, err)
	}
	if rp, _ := svc.Conversations(ctx, 2, true, 0, ""); len(rp.Conversations) != 1 || !rp.Conversations[0].Muted {
		t.Errorf("requests = %+v", rp.Conversations)
	}
	if mp, _ := svc.Messages(ctx, 2, 1, 0, ""); !mp.Muted || len(mp.Messages) != 1 {
		t.Errorf("thread = %+v", mp)
	}
	// 靜音只影響自己這一側：1 看 2 不是靜音
	if mp, _ := svc.Messages(ctx, 1, 2, 0, ""); mp.Muted {
		t.Error("muted is one-sided")
	}

	// 解除靜音：恢復
	if err := svc.SetMuted(ctx, 2, 1, false); err != nil {
		t.Fatal(err)
	}
	waitFor("unmuted", func(s InboxState) bool { return s.UnreadConversations == 1 && s.Requests == 0 })

	// 刪除帳號後的事件不建立副本
	if err := svc.DeleteUser(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetMuted(ctx, 2, 4, true); err != nil {
		t.Fatal(err)
	}
	if muted, err := store.New(pool).IsMuted(ctx, store.IsMutedParams{UserID: 2, MutedID: 4}); err != nil || muted {
		t.Errorf("muted a deleted user: %v, %v", muted, err)
	}
}
