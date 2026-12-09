package service

import (
	"errors"
	"testing"
)

func TestBookmarks(t *testing.T) {
	svc, ctx := newSvc(t)
	a, _ := svc.Create(ctx, 1, "a", 0, nil)
	b, _ := svc.Create(ctx, 1, "b", 0, nil)
	rt, _ := svc.Retweet(ctx, 3, b.ID)

	for range 2 { // 冪等
		if err := svc.Bookmark(ctx, 2, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Bookmark(ctx, 2, rt.ID); err != nil { // 對轉推 → 原文
		t.Fatal(err)
	}
	if err := svc.Bookmark(ctx, 2, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("bookmark missing: err = %v", err)
	}

	if v, _ := svc.Get(ctx, 2, a.ID); !v.Bookmarked {
		t.Error("viewer 2 does not see bookmarked")
	}
	if v, _ := svc.Get(ctx, 1, a.ID); v.Bookmarked {
		t.Error("author sees another user's bookmark")
	}
	if v, _ := svc.Get(ctx, 2, rt.ID); v.Bookmarked || v.Original == nil || !v.Original.Bookmarked {
		t.Errorf("retweet row: bookmarked=%v original=%+v", v.Bookmarked, v.Original)
	}

	// 最近加入的在前；分頁
	p1, err := svc.ListBookmarked(ctx, 2, 1, "")
	if err != nil || len(p1.Tweets) != 1 || p1.Tweets[0].ID != b.ID || p1.NextPageToken == "" {
		t.Fatalf("page 1 = %+v, %v", p1, err)
	}
	p2, err := svc.ListBookmarked(ctx, 2, 1, p1.NextPageToken)
	if err != nil || len(p2.Tweets) != 1 || p2.Tweets[0].ID != a.ID || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %+v, %v", p2, err)
	}
	if !p1.Tweets[0].Bookmarked {
		t.Error("listed bookmark not marked bookmarked")
	}
	if p, _ := svc.ListBookmarked(ctx, 3, 0, ""); len(p.Tweets) != 0 {
		t.Errorf("user 3 sees bookmarks: %+v", p.Tweets)
	}

	for range 2 { // 冪等
		if err := svc.Unbookmark(ctx, 2, rt.ID); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := svc.Get(ctx, 2, b.ID); v.Bookmarked {
		t.Error("still bookmarked after unbookmark")
	}

	// 貼文刪除時書籤一併刪除；之後移除書籤不報錯
	if err := svc.Delete(ctx, 1, a.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListBookmarked(ctx, 2, 0, ""); len(p.Tweets) != 0 {
		t.Errorf("deleted tweet still bookmarked: %+v", p.Tweets)
	}
	if err := svc.Unbookmark(ctx, 2, a.ID); err != nil {
		t.Errorf("unbookmark deleted: %v", err)
	}
	// 書籤不發事件：只有發文、轉推、刪除
	for ty := range eventTypes(t, svc) {
		if ty != "TweetCreated" && ty != "TweetDeleted" {
			t.Errorf("unexpected event %s", ty)
		}
	}
}

func TestBookmarksBlocked(t *testing.T) {
	svc, ctx := newSvc(t)
	tw, _ := svc.Create(ctx, 1, "a", 0, nil)
	if err := svc.Bookmark(ctx, 2, tw.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Block(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListBookmarked(ctx, 2, 0, ""); len(p.Tweets) != 0 {
		t.Errorf("blocked author's tweet listed: %+v", p.Tweets)
	}
	other, _ := svc.Create(ctx, 1, "b", 0, nil)
	if err := svc.Bookmark(ctx, 2, other.ID); !errors.Is(err, ErrBlocked) {
		t.Errorf("bookmark blocked author: err = %v", err)
	}
	if err := svc.Unblock(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListBookmarked(ctx, 2, 0, ""); len(p.Tweets) != 1 {
		t.Errorf("after unblock = %+v", p.Tweets)
	}
}
