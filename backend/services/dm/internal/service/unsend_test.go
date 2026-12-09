package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

func TestUnsend(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	media := &fakeMedia{}
	svc.WithMedia(media)
	media.add(1, 1, mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY, time.Now())
	g.set(&g.follows, 2, 1, true)

	m, err := svc.Send(ctx, 1, 2, "說錯話了", []MediaInput{{MediaID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if until := UnsendableUntil(m, 1); !until.Equal(m.CreatedAt.Add(UnsendWindow)) {
		t.Errorf("unsendable until = %v", until)
	}
	if !UnsendableUntil(m, 2).IsZero() {
		t.Errorf("recipient can unsend")
	}
	before, _ := svc.UnreadConversations(ctx, 2)
	if before != 1 {
		t.Fatalf("unread before = %d", before)
	}

	// 收件者不能收回；不在對話中的訊息找不到
	if _, err := svc.Unsend(ctx, 2, 1, m.ID); !errors.Is(err, ErrNotSender) {
		t.Errorf("recipient unsend: %v", err)
	}
	if _, err := svc.Unsend(ctx, 1, 3, m.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("wrong conversation: %v", err)
	}

	for range 2 { // 已收回時視為成功
		u, err := svc.Unsend(ctx, 1, 2, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		if u.UnsentAt.IsZero() || u.Text != "" || !UnsendableUntil(u, 1).IsZero() {
			t.Errorf("unsent = %+v", u)
		}
	}
	// 雙方都看到已收回、沒有文字與圖片；收回的訊息不算未讀
	for _, viewer := range []int64{1, 2} {
		p, err := svc.Messages(ctx, viewer, 3-viewer, 0, "")
		if err != nil || len(p.Messages) != 1 || p.Messages[0].UnsentAt.IsZero() || p.Messages[0].Text != "" || len(p.Messages[0].Media) != 0 {
			t.Errorf("viewer %d: %+v, %v", viewer, p.Messages, err)
		}
		c, _ := svc.Conversations(ctx, viewer, false, 0, "")
		if len(c.Conversations) != 1 || c.Conversations[0].LastMessage == nil || c.Conversations[0].LastMessage.UnsentAt.IsZero() {
			t.Errorf("viewer %d conversations: %+v", viewer, c.Conversations)
		}
	}
	if n, _ := svc.UnreadConversations(ctx, 2); n != 0 {
		t.Errorf("unread after unsend = %d", n)
	}
	if c, _ := svc.Conversations(ctx, 2, false, 0, ""); c.Conversations[0].Unread != 0 {
		t.Errorf("unread count = %d", c.Conversations[0].Unread)
	}
	// 收件匣的 change_version 改變（兩位參與者）
	for _, u := range []int64{1, 2} {
		var v int64
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM participants WHERE user_id = $1 AND changed_at IS NOT NULL`, u).Scan(&v)
		if v != 1 {
			t.Errorf("participant %d not touched", u)
		}
	}
	// 只發出一次 DirectMessageUnsent，含原本的圖片
	rows, _ := pool.Query(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.DirectMessageUnsent'`)
	var evs []*eventsv1.DirectMessageUnsent
	for rows.Next() {
		var b []byte
		_ = rows.Scan(&b)
		ev := &eventsv1.DirectMessageUnsent{}
		_ = proto.Unmarshal(b, ev)
		evs = append(evs, ev)
	}
	if len(evs) != 1 || evs[0].GetMessageId() != m.ID || evs[0].GetSenderId() != 1 || evs[0].GetRecipientId() != 2 || !slices.Equal(evs[0].GetMediaIds(), []int64{1}) {
		t.Errorf("events = %v", evs)
	}

	// 超過 24 小時不能收回
	old, _ := svc.Send(ctx, 1, 2, "很久以前", nil)
	svc.now = func() time.Time { return time.Now().Add(UnsendWindow + time.Minute) }
	if _, err := svc.Unsend(ctx, 1, 2, old.ID); !errors.Is(err, ErrUnsendWindowClosed) {
		t.Errorf("after window: %v", err)
	}
}

func TestDeleteMessageAndConversation(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	g.set(&g.follows, 2, 1, true)
	g.set(&g.follows, 1, 2, true)
	send := func(from, to int64, text string) Message {
		t.Helper()
		m, err := svc.Send(ctx, from, to, text, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	texts := func(viewer, peer int64) []string {
		t.Helper()
		p, err := svc.Messages(ctx, viewer, peer, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range p.Messages {
			out = append(out, m.Text)
		}
		return out
	}
	a := send(1, 2, "a")
	b := send(2, 1, "b")

	// 1 刪除 b（只對自己）：1 看不到，2 照常；列表顯示 1 看得到的最新一則
	for range 2 {
		if err := svc.DeleteMessage(ctx, 1, 2, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := texts(1, 2); !slices.Equal(got, []string{"a"}) {
		t.Errorf("1 sees %v", got)
	}
	if got := texts(2, 1); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("2 sees %v", got)
	}
	if c, _ := svc.Conversations(ctx, 1, false, 0, ""); len(c.Conversations) != 1 || c.Conversations[0].LastMessage.ID != a.ID {
		t.Errorf("1's conversation = %+v", c.Conversations)
	}
	if err := svc.DeleteMessage(ctx, 3, 2, a.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("not in conversation: %v", err)
	}
	// 兩則都刪了：對話仍在列表，但沒有最後一則
	if err := svc.DeleteMessage(ctx, 1, 2, a.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := svc.Conversations(ctx, 1, false, 0, ""); len(c.Conversations) != 1 || c.Conversations[0].LastMessage != nil {
		t.Errorf("all deleted: %+v", c.Conversations)
	}

	// 2 刪除對話：列表沒有、訊息看不到、未讀清除；1 不受影響
	send(1, 2, "c")
	if n, _ := svc.UnreadConversations(ctx, 2); n != 1 {
		t.Fatalf("unread = %d", n)
	}
	for range 2 {
		if err := svc.DeleteConversation(ctx, 2, 1); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := svc.Conversations(ctx, 2, false, 0, ""); len(c.Conversations) != 0 {
		t.Errorf("2's list after delete = %+v", c.Conversations)
	}
	if got := texts(2, 1); len(got) != 0 {
		t.Errorf("2 sees %v after delete", got)
	}
	if n, _ := svc.UnreadConversations(ctx, 2); n != 0 {
		t.Errorf("unread after delete = %d", n)
	}
	if got := texts(1, 2); !slices.Equal(got, []string{"c"}) {
		t.Errorf("1 sees %v", got)
	}
	// 新訊息：對話重新出現，只有新的訊息
	send(1, 2, "d")
	if c, _ := svc.Conversations(ctx, 2, false, 0, ""); len(c.Conversations) != 1 || c.Conversations[0].LastMessage.Text != "d" || c.Conversations[0].Unread != 1 {
		t.Errorf("reappeared = %+v", c.Conversations)
	}
	if got := texts(2, 1); !slices.Equal(got, []string{"d"}) {
		t.Errorf("2 sees %v", got)
	}
	// 刪除對話不影響「可以回覆」（對方曾傳過訊息）
	g.set(&g.follows, 1, 2, false)
	if _, err := svc.Send(ctx, 2, 1, "reply", nil); err != nil {
		t.Errorf("reply after delete: %v", err)
	}
}

func TestGetMessage(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	g.set(&g.follows, 2, 1, true)
	m1, err := svc.Send(ctx, 1, 2, "第一則", nil)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := svc.Send(ctx, 1, 2, "第二則", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, viewer := range [][2]int64{{1, 2}, {2, 1}} {
		got, err := svc.GetMessage(ctx, viewer[0], viewer[1], m1.ID)
		if err != nil || got.Text != "第一則" || got.SenderID != 1 || got.RecipientID != 2 {
			t.Errorf("viewer %d: %+v, %v", viewer[0], got, err)
		}
	}
	// 不是參與者（對方填錯）：找不到
	if _, err := svc.GetMessage(ctx, 3, 1, m1.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("outsider: %v", err)
	}
	// 自己刪除的、刪除對話之前的：找不到；對方仍看得到
	if err := svc.DeleteMessage(ctx, 2, 1, m2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetMessage(ctx, 2, 1, m2.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("hidden: %v", err)
	}
	if err := svc.DeleteConversation(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetMessage(ctx, 2, 1, m1.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Errorf("cleared: %v", err)
	}
	if _, err := svc.GetMessage(ctx, 1, 2, m1.ID); err != nil {
		t.Errorf("sender after recipient cleared: %v", err)
	}
	// 收回的照常回傳，文字為空
	if _, err := svc.Unsend(ctx, 1, 2, m1.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.GetMessage(ctx, 1, 2, m1.ID); err != nil || got.Text != "" || got.UnsentAt.IsZero() {
		t.Errorf("unsent: %+v, %v", got, err)
	}
}
