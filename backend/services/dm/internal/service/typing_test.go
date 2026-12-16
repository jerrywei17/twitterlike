package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/live"
)

func TestTyping(t *testing.T) {
	svc, g, pool := newTest(t)
	g.set(&g.follows, 2, 1, true) // 1 可以直接傳給 2
	l := NewListener(pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()
	waitListening(t, pool)

	// WatchInbox 的 goroutine 也會呼叫 svc.now，所以啟動前就換好，之後只改位移（避免 data race）。
	var nowOffset atomic.Int64
	svc.now = func() time.Time { return time.Now().Add(time.Duration(nowOffset.Load())) }

	states := make(chan InboxState, 20)
	go func() {
		_ = svc.WatchInbox(ctx, l, live.WatchConfig{}, 2, func(s InboxState) error { states <- s; return nil })
	}()
	next := func() InboxState {
		t.Helper()
		select {
		case s := <-states:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no update")
			return InboxState{}
		}
	}
	quiet := func() {
		t.Helper()
		select {
		case s := <-states:
			t.Fatalf("unexpected update %+v", s.Typing())
		case <-time.After(300 * time.Millisecond):
		}
	}
	next() // 初始

	// 1 正在輸入：2 看到，到期時間約 TypingTTL 後
	before := time.Now()
	if err := svc.SetTyping(ctx, 1, 2, true); err != nil {
		t.Fatal(err)
	}
	ty := next().Typing()
	if len(ty) != 1 || ty[0].UserID != 1 || ty[0].Expires.Before(before.Add(TypingTTL-time.Second)) || ty[0].Expires.After(time.Now().Add(TypingTTL)) {
		t.Fatalf("typing = %+v", ty)
	}
	// 傳送訊息後清除（同一個更新裡有新訊息、沒有正在輸入）
	if _, err := svc.Send(ctx, 1, 2, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if s := next(); len(s.Typing()) != 0 || s.LatestMessageID == 0 {
		t.Fatalf("after send = %+v, %+v", s, s.Typing())
	}
	// 明確停止
	if err := svc.SetTyping(ctx, 1, 2, true); err != nil {
		t.Fatal(err)
	}
	if len(next().Typing()) != 1 {
		t.Fatal("typing again")
	}
	if err := svc.SetTyping(ctx, 1, 2, false); err != nil {
		t.Fatal(err)
	}
	if len(next().Typing()) != 0 {
		t.Fatal("stop")
	}

	// 3 不能直接傳給 2（訊息請求）：2 看不到，但呼叫成功
	if err := svc.SetTyping(ctx, 3, 2, true); err != nil {
		t.Fatal(err)
	}
	quiet()
	// 封鎖：看不到
	g.set(&g.blocks, 2, 1, true)
	if err := svc.SetTyping(ctx, 1, 2, true); err != nil {
		t.Fatal(err)
	}
	quiet()
	g.set(&g.blocks, 2, 1, false)

	// 過期的不回傳：寫入已過期的列不會產生更新
	nowOffset.Store(int64(-TypingTTL - time.Second))
	if err := svc.SetTyping(ctx, 1, 2, true); err != nil {
		t.Fatal(err)
	}
	nowOffset.Store(0)
	quiet() // 狀態沒有改變（仍沒有人在輸入）

	if err := svc.SetTyping(ctx, 1, 1, true); err == nil {
		t.Error("self: want error")
	}
}
