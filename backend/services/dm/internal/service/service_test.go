package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/dm/migrations"
)

// fakeGraph：follows[a][b] 表示 a 追蹤 b；blocks[a][b] 表示 a 封鎖 b。
type fakeGraph struct {
	mu      sync.Mutex
	follows map[int64]map[int64]bool
	blocks  map[int64]map[int64]bool
	err     error
}

func (g *fakeGraph) set(m *map[int64]map[int64]bool, a, b int64, v bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if *m == nil {
		*m = map[int64]map[int64]bool{}
	}
	if (*m)[a] == nil {
		(*m)[a] = map[int64]bool{}
	}
	(*m)[a][b] = v
}

func (g *fakeGraph) GetRelationships(ctx context.Context, req *graphv1.GetRelationshipsRequest) (*graphv1.GetRelationshipsResponse, error) {
	me, ok := authctx.UserID(ctx)
	if !ok {
		return nil, errors.New("no caller")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return nil, g.err
	}
	resp := &graphv1.GetRelationshipsResponse{}
	for _, id := range req.GetUserIds() {
		resp.Relationships = append(resp.Relationships, &graphv1.Relationship{
			UserId: id, Following: g.follows[me][id], FollowedBy: g.follows[id][me],
			Blocking: g.blocks[me][id], BlockedBy: g.blocks[id][me],
		})
	}
	return resp, nil
}

type fakeUsers struct{ missing map[int64]bool }

func (u fakeUsers) GetProfile(_ context.Context, req *userv1.GetProfileRequest) (*userv1.GetProfileResponse, error) {
	if u.missing[req.GetUserId()] {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no user"))
	}
	return &userv1.GetProfileResponse{Profile: &userv1.Profile{UserId: req.GetUserId()}}, nil
}

type seqIDs struct{ n atomic.Int64 }

func (s *seqIDs) Next() (int64, error) { return 1000 + s.n.Add(1), nil }

func newTest(t *testing.T) (*Service, *fakeGraph, *pgxpool.Pool) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	g := &fakeGraph{}
	return New(pool, &seqIDs{}, g, fakeUsers{missing: map[int64]bool{404: true}}), g, pool
}

func deniedReason(err error) dmv1.DmDeniedReason {
	var d *DeniedError
	if errors.As(err, &d) {
		return d.Reason
	}
	return -1
}

func TestSendPermissions(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()

	// 2 沒有追蹤 1、且不接受訊息請求：1 不能先傳（接受請求時見 TestMessageRequests）
	if _, err := svc.UpdateSettings(ctx, 2, Settings{AllowMessageRequests: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, 1, 2, "hi", nil); deniedReason(err) != dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED {
		t.Fatalf("send without follow: %v", err)
	}
	// 2 追蹤 1：1 可以傳；2 雖然沒被 1 追蹤，但收到過 1 的訊息，可以回覆
	g.set(&g.follows, 2, 1, true)
	if _, err := svc.Send(ctx, 1, 2, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, 2, 1, "hello", nil); err != nil {
		t.Fatalf("reply: %v", err)
	}
	// 2 取消追蹤後，1 仍可以傳（2 傳過訊息給 1）
	g.set(&g.follows, 2, 1, false)
	if _, err := svc.Send(ctx, 1, 2, "still here", nil); err != nil {
		t.Fatalf("after unfollow: %v", err)
	}
	// 任一方封鎖：雙方都不行
	g.set(&g.blocks, 2, 1, true)
	for _, pair := range [][2]int64{{1, 2}, {2, 1}} {
		if _, err := svc.Send(ctx, pair[0], pair[1], "x", nil); deniedReason(err) != dmv1.DmDeniedReason_DM_DENIED_REASON_BLOCKED {
			t.Fatalf("%v blocked: %v", pair, err)
		}
	}

	// 驗證
	for name, tc := range map[string]struct {
		to   int64
		text string
		want error
	}{
		"self":     {1, "x", ErrInvalidArgument},
		"empty":    {3, "  \n", ErrInvalidArgument},
		"too long": {3, strings.Repeat("字", MaxTextLength+1), ErrInvalidArgument},
		"no user":  {404, "x", ErrNotFound},
	} {
		if _, err := svc.Send(ctx, 1, tc.to, tc.text, nil); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	g.set(&g.follows, 3, 1, true)
	if _, err := svc.Send(ctx, 1, 3, strings.Repeat("字", MaxTextLength), nil); err != nil {
		t.Errorf("max length: %v", err)
	}
	// graph 無法使用
	g.mu.Lock()
	g.err = errors.New("down")
	g.mu.Unlock()
	if _, err := svc.Send(ctx, 1, 3, "x", nil); !errors.Is(err, ErrUpstream) {
		t.Errorf("graph down: %v", err)
	}
}

func TestConversationsAndRead(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	for _, u := range []int64{2, 3, 4} {
		g.set(&g.follows, u, 1, true)
		g.set(&g.follows, 1, u, true)
	}
	send := func(from, to int64, text string) Message {
		t.Helper()
		m, err := svc.Send(ctx, from, to, text, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m1 := send(1, 2, "a")
	m2 := send(2, 1, "b")
	send(3, 1, "c")
	send(3, 1, "d")
	last := send(1, 4, "e")

	n, err := svc.UnreadConversations(ctx, 1)
	if err != nil || n != 2 {
		t.Fatalf("unread conversations = %d, %v; want 2", n, err)
	}
	p, err := svc.Conversations(ctx, 1, false, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Conversations) != 2 || p.NextPageToken == "" {
		t.Fatalf("page 1 = %+v", p)
	}
	if c := p.Conversations[0]; c.PeerID != 4 || c.LastMessage.ID != last.ID || c.Unread != 0 || c.LastMessage.RecipientID != 4 {
		t.Errorf("first = %+v", c)
	}
	if c := p.Conversations[1]; c.PeerID != 3 || c.Unread != 2 || c.LastMessage.Text != "d" || c.LastMessage.RecipientID != 1 {
		t.Errorf("second = %+v", c)
	}
	p2, err := svc.Conversations(ctx, 1, false, 2, p.NextPageToken)
	if err != nil || len(p2.Conversations) != 1 || p2.Conversations[0].PeerID != 2 || p2.Conversations[0].Unread != 1 || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %+v, %v", p2, err)
	}

	// 已讀：2 讀到 1 的訊息
	mp, err := svc.Messages(ctx, 2, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// 1 還沒讀 2 的回覆：已讀位置停在 1 自己送出的那則
	if len(mp.Messages) != 2 || mp.Messages[0].ID != m2.ID || mp.PeerLastReadID != m1.ID || mp.DeniedReason != 0 {
		t.Fatalf("messages = %+v", mp)
	}
	if err := svc.MarkRead(ctx, 1, 2, 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkRead(ctx, 1, 3, 1); err != nil { // 位置在最舊一則之前：仍然未讀
		t.Fatal(err)
	}
	if n, _ := svc.UnreadConversations(ctx, 1); n != 1 {
		t.Fatalf("after read: %d", n)
	}
	mp, _ = svc.Messages(ctx, 2, 1, 0, "")
	if mp.PeerLastReadID != m2.ID {
		t.Errorf("peer last read = %d, want %d", mp.PeerLastReadID, m2.ID)
	}
	// 已讀位置不倒退
	if err := svc.MarkRead(ctx, 1, 2, 1); err != nil {
		t.Fatal(err)
	}
	if mp, _ = svc.Messages(ctx, 2, 1, 0, ""); mp.PeerLastReadID != m2.ID {
		t.Errorf("read went backwards: %d", mp.PeerLastReadID)
	}

	// 訊息分頁
	mp, err = svc.Messages(ctx, 1, 3, 1, "")
	if err != nil || len(mp.Messages) != 1 || mp.Messages[0].Text != "d" || mp.NextPageToken == "" {
		t.Fatalf("msg page 1 = %+v, %v", mp, err)
	}
	mp, err = svc.Messages(ctx, 1, 3, 1, mp.NextPageToken)
	if err != nil || len(mp.Messages) != 1 || mp.Messages[0].Text != "c" {
		t.Fatalf("msg page 2 = %+v, %v", mp, err)
	}
	// 沒有對話：空列表；對方沒追蹤、沒傳過、且不接受訊息請求時 can_send 為 false
	if _, err := svc.UpdateSettings(ctx, 9, Settings{AllowMessageRequests: false}); err != nil {
		t.Fatal(err)
	}
	mp, err = svc.Messages(ctx, 1, 9, 0, "")
	if err != nil || len(mp.Messages) != 0 || mp.DeniedReason != dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED {
		t.Fatalf("empty = %+v, %v", mp, err)
	}
	if _, err := svc.Messages(ctx, 1, 1, 0, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("self: %v", err)
	}
}

func TestDeleteUser(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	g.set(&g.follows, 2, 1, true)
	g.set(&g.follows, 3, 1, true)
	if _, err := svc.Send(ctx, 1, 2, "a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, 1, 3, "b", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(ctx, 2); err != nil { // 冪等
		t.Fatal(err)
	}
	p, _ := svc.Conversations(ctx, 1, false, 0, "")
	if len(p.Conversations) != 1 || p.Conversations[0].PeerID != 3 {
		t.Fatalf("after delete = %+v", p)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM messages WHERE user_low = 2 OR user_high = 2").Scan(&n); err != nil || n != 0 {
		t.Fatalf("messages left = %d, %v", n, err)
	}
	if _, err := svc.Send(ctx, 1, 2, "x", nil); !errors.Is(err, ErrUserDeleted) {
		t.Fatalf("send to deleted: %v", err)
	}
}

func TestWatchInbox(t *testing.T) {
	svc, g, pool := newTest(t)
	g.set(&g.follows, 2, 1, true)
	l := NewListener(pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()
	waitListening(t, pool)

	states := make(chan InboxState, 10)
	done := make(chan error, 1)
	go func() {
		done <- svc.WatchInbox(ctx, l, live.WatchConfig{}, 2, func(s InboxState) error { states <- s; return nil })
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
	if s := next(); s != (InboxState{}) {
		t.Fatalf("initial = %+v", s)
	}
	m, err := svc.Send(ctx, 1, 2, "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := next(); s.UnreadConversations != 1 || s.LatestMessageID != m.ID {
		t.Fatalf("after receive = %+v", s)
	}
	if err := svc.MarkRead(ctx, 2, 1, 0); err != nil {
		t.Fatal(err)
	}
	if s := next(); s.UnreadConversations != 0 || s.ReadVersion != 0 {
		t.Fatalf("after own read = %+v", s)
	}
	// 2 回覆、1 讀了：2 的 read_version 改變
	if _, err := svc.Send(ctx, 2, 1, "yo", nil); err != nil {
		t.Fatal(err)
	}
	after := next()
	if err := svc.MarkRead(ctx, 1, 2, 0); err != nil {
		t.Fatal(err)
	}
	if s := next(); s.ReadVersion == 0 || s.LatestMessageID != after.LatestMessageID {
		t.Fatalf("after peer read = %+v", s)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch returned %v", err)
	}
}

func waitListening(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for range 50 {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND query = 'LISTEN `+InboxChannel+`'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("listener not ready")
}
