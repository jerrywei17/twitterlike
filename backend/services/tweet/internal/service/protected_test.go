package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
)

// fakeGraph：follows[a][b] 表示 a 追蹤 b。
type fakeGraph struct {
	mu      sync.Mutex
	follows map[int64]map[int64]bool
	err     error
	calls   int
}

func (g *fakeGraph) GetRelationships(ctx context.Context, req *graphv1.GetRelationshipsRequest) (*graphv1.GetRelationshipsResponse, error) {
	me, ok := authctx.UserID(ctx)
	if !ok {
		return nil, errors.New("no caller")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.err != nil {
		return nil, g.err
	}
	out := &graphv1.GetRelationshipsResponse{}
	for _, id := range req.GetUserIds() {
		out.Relationships = append(out.Relationships, &graphv1.Relationship{UserId: id, Following: g.follows[me][id]})
	}
	return out, nil
}

func TestProtectedVisibility(t *testing.T) {
	svc, ctx := newSvc(t)
	g := &fakeGraph{follows: map[int64]map[int64]bool{2: {1: true}}} // 2 追蹤 1；3 沒有
	svc.WithGraph(g)

	tw, err := svc.Create(ctx, 1, "secret #private", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := svc.Create(ctx, 4, "public", 0, nil)
	rt, _ := svc.Retweet(ctx, 2, tw.ID) // 1 還沒受保護時被轉推
	if err := svc.SetProtected(ctx, 1, true); err != nil {
		t.Fatal(err)
	}

	// 單則
	for _, viewer := range []int64{1, 2} {
		if _, err := svc.Get(ctx, viewer, tw.ID); err != nil {
			t.Errorf("viewer %d get: %v", viewer, err)
		}
	}
	for _, viewer := range []int64{3, 0} {
		if _, err := svc.Get(ctx, viewer, tw.ID); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d get: %v, want ErrProtected", viewer, err)
		}
		// 別人的轉推：原文看不到就略過
		if _, err := svc.Get(ctx, viewer, rt.ID); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d get retweet: %v", viewer, err)
		}
		if vs, _ := svc.BatchGet(ctx, viewer, []int64{tw.ID, rt.ID, pub.ID}); len(vs) != 1 || vs[0].ID != pub.ID {
			t.Errorf("viewer %d batch = %d items", viewer, len(vs))
		}
		if _, err := svc.ListByAuthor(ctx, viewer, 1, false, 0, ""); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d list: %v", viewer, err)
		}
		if _, err := svc.ListLiked(ctx, viewer, 1, 0, ""); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d liked: %v", viewer, err)
		}
		for name, f := range map[string]func() error{
			"replies": func() error { _, err := svc.ListReplies(ctx, viewer, tw.ID, 0, ""); return err },
			"quotes":  func() error { _, err := svc.ListQuotes(ctx, viewer, tw.ID, 0, ""); return err },
			"likers":  func() error { _, err := svc.ListLikingUsers(ctx, viewer, tw.ID, 0, ""); return err },
			"rters":   func() error { _, err := svc.ListRetweetingUsers(ctx, viewer, tw.ID, 0, ""); return err },
		} {
			if err := f(); !errors.Is(err, ErrProtected) {
				t.Errorf("viewer %d %s: %v", viewer, name, err)
			}
		}
		p, err := svc.Search(ctx, viewer, "secret", 0, "")
		if err != nil || len(p.Tweets) != 0 {
			t.Errorf("viewer %d search = %d, %v", viewer, len(p.Tweets), err)
		}
	}
	if p, err := svc.ListByAuthor(ctx, 2, 1, false, 0, ""); err != nil || len(p.Tweets) != 1 {
		t.Errorf("follower list = %+v, %v", p, err)
	}
	if p, _ := svc.Search(ctx, 2, "secret", 0, ""); len(p.Tweets) != 1 {
		t.Errorf("follower search = %d", len(p.Tweets))
	}

	// 互動：追蹤者可以按讚、書籤、回覆；不能轉推或引用。非追蹤者都不行。
	if err := svc.Like(ctx, 2, tw.ID); err != nil {
		t.Errorf("follower like: %v", err)
	}
	if err := svc.Bookmark(ctx, 2, tw.ID); err != nil {
		t.Errorf("follower bookmark: %v", err)
	}
	if _, err := svc.Post(ctx, 2, Draft{Text: "reply", InReplyTo: tw.ID}); err != nil {
		t.Errorf("follower reply: %v", err)
	}
	if _, err := svc.Retweet(ctx, 3, pub.ID); err != nil { // 公開的照常
		t.Fatal(err)
	}
	if err := svc.Unretweet(ctx, 2, tw.ID); err != nil { // 轉推是在受保護之前；先取消
		t.Fatal(err)
	}
	if _, err := svc.Retweet(ctx, 2, tw.ID); !errors.Is(err, ErrProtected) {
		t.Errorf("follower retweet: %v", err)
	}
	if _, err := svc.Post(ctx, 2, Draft{Text: "q", QuoteOf: tw.ID}); !errors.Is(err, ErrProtected) {
		t.Errorf("follower quote: %v", err)
	}
	if _, err := svc.Retweet(ctx, 1, tw.ID); err != nil { // 作者本人可以
		t.Errorf("author retweet: %v", err)
	}
	for name, f := range map[string]func() error{
		"like":     func() error { return svc.Like(ctx, 3, tw.ID) },
		"bookmark": func() error { return svc.Bookmark(ctx, 3, tw.ID) },
		"reply":    func() error { _, err := svc.Post(ctx, 3, Draft{Text: "x", InReplyTo: tw.ID}); return err },
	} {
		if err := f(); !errors.Is(err, ErrProtected) {
			t.Errorf("non-follower %s: %v", name, err)
		}
	}

	// 引用了受保護貼文的公開貼文：非追蹤者看得到貼文本身，但不附上被引用的貼文
	_ = svc.SetProtected(ctx, 1, false)
	quote, err := svc.Post(ctx, 4, Draft{Text: "quoting", QuoteOf: tw.ID})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.SetProtected(ctx, 1, true)
	if v, err := svc.Get(ctx, 3, quote.ID); err != nil || v.Quoted != nil {
		t.Errorf("quote seen by non-follower = %+v, %v", v.Quoted, err)
	}
	if v, err := svc.Get(ctx, 2, quote.ID); err != nil || v.Quoted == nil {
		t.Errorf("quote seen by follower = %+v, %v", v.Quoted, err)
	}

	// graph 無法使用：當作沒追蹤（不外洩）
	g.mu.Lock()
	g.err = errors.New("down")
	g.mu.Unlock()
	if _, err := svc.Get(ctx, 2, tw.ID); !errors.Is(err, ErrProtected) {
		t.Errorf("graph down: %v", err)
	}
	// 公開帳號不需要問 graph
	g.mu.Lock()
	g.err, g.calls = nil, 0
	g.mu.Unlock()
	if _, err := svc.Get(ctx, 3, pub.ID); err != nil || g.calls != 0 {
		t.Errorf("public get: %v, graph calls = %d", err, g.calls)
	}
	// 改回公開：所有人都看得到
	_ = svc.SetProtected(ctx, 1, false)
	if _, err := svc.Get(ctx, 0, tw.ID); err != nil {
		t.Errorf("after unprotect: %v", err)
	}
}

func TestTrendingExcludesProtected(t *testing.T) {
	svc, ctx := newSvc(t)
	_, _ = svc.Create(ctx, 1, "#hidden", 0, nil)
	_ = svc.SetProtected(ctx, 1, true)
	_, _ = svc.Create(ctx, 2, "#shown", 0, nil)
	ts, err := svc.Trending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 1 || ts[0].Tag != "shown" {
		t.Fatalf("trending = %+v", ts)
	}
}
