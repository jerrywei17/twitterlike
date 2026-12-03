package service

import (
	"errors"
	"testing"
)

func TestPinTweet(t *testing.T) {
	svc, ctx := newSvc(t)
	a, _ := svc.Create(ctx, 1, "a", 0, nil)
	b, _ := svc.Create(ctx, 1, "b", 0, nil)
	other, _ := svc.Create(ctx, 2, "other", 0, nil)
	rt, _ := svc.Retweet(ctx, 1, other.ID)

	if err := svc.Pin(ctx, 1, other.ID); !errors.Is(err, ErrPermissionDenied) {
		t.Errorf("pin others' tweet: err = %v", err)
	}
	if err := svc.Pin(ctx, 1, rt.ID); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("pin retweet: err = %v", err)
	}
	if err := svc.Pin(ctx, 1, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("pin missing: err = %v", err)
	}

	for range 2 { // 冪等
		if err := svc.Pin(ctx, 1, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	// 第一頁附上釘選；其他頁、回覆分頁不附
	p, err := svc.ListByAuthor(ctx, 0, 1, false, 1, "")
	if err != nil || p.Pinned == nil || p.Pinned.ID != a.ID || !p.Pinned.Pinned {
		t.Fatalf("page 1 pinned = %+v, %v", p.Pinned, err)
	}
	if p2, _ := svc.ListByAuthor(ctx, 0, 1, false, 1, p.NextPageToken); p2.Pinned != nil {
		t.Error("pinned on page 2")
	}
	if pr, _ := svc.ListByAuthor(ctx, 0, 1, true, 20, ""); pr.Pinned != nil {
		t.Error("pinned on replies tab")
	}
	if v, _ := svc.Get(ctx, 2, a.ID); !v.Pinned {
		t.Error("Get: pinned flag not set")
	}

	// 取代先前釘選的
	if err := svc.Pin(ctx, 1, b.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.Get(ctx, 0, a.ID); v.Pinned {
		t.Error("old pin still set")
	}
	// 取消別則：不動作
	if err := svc.Unpin(ctx, 1, a.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListByAuthor(ctx, 0, 1, false, 20, ""); p.Pinned == nil || p.Pinned.ID != b.ID {
		t.Errorf("pinned = %+v, want b", p.Pinned)
	}
	if err := svc.Unpin(ctx, 1, b.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListByAuthor(ctx, 0, 1, false, 20, ""); p.Pinned != nil {
		t.Errorf("after unpin: %+v", p.Pinned)
	}

	// 刪除貼文時釘選隨之取消
	_ = svc.Pin(ctx, 1, a.ID)
	if err := svc.Delete(ctx, 1, a.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListByAuthor(ctx, 0, 1, false, 20, ""); p.Pinned != nil {
		t.Errorf("deleted tweet still pinned: %+v", p.Pinned)
	}
}

func TestPinnedHiddenWhenBlocked(t *testing.T) {
	svc, ctx := newSvc(t)
	a, _ := svc.Create(ctx, 1, "a", 0, nil)
	_ = svc.Pin(ctx, 1, a.ID)
	_ = svc.Block(ctx, 1, 2)
	if _, err := svc.ListByAuthor(ctx, 2, 1, false, 20, ""); !errors.Is(err, ErrBlocked) {
		t.Errorf("blocked viewer: err = %v", err)
	}
	if p, _ := svc.ListByAuthor(ctx, 3, 1, false, 20, ""); p.Pinned == nil {
		t.Error("unrelated viewer does not see pin")
	}
}
