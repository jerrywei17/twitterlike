package service

import (
	"errors"
	"testing"
)

func TestSuspendedHidden(t *testing.T) {
	svc, ctx := newSvc(t)
	tw, err := svc.Create(ctx, 1, "bad tweet", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	rt, _ := svc.Retweet(ctx, 2, tw.ID)
	if err := svc.SetSuspended(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []int64{0, 1, 2} {
		if _, err := svc.Get(ctx, viewer, tw.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("viewer %d get: err = %v, want ErrNotFound", viewer, err)
		}
	}
	if vs, _ := svc.BatchGet(ctx, 3, []int64{tw.ID, rt.ID}); len(vs) != 0 {
		t.Errorf("batch get = %d views, want 0 (retweet of suspended author hidden too)", len(vs))
	}
	if p, err := svc.ListByAuthor(ctx, 3, 1, false, 20, ""); err != nil || len(p.Tweets) != 0 {
		t.Errorf("list by suspended author: %+v, %v (want empty page)", p, err)
	}
	if err := svc.Like(ctx, 3, tw.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("like: err = %v, want ErrNotFound", err)
	}

	if err := svc.SetSuspended(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, 3, tw.ID); err != nil {
		t.Errorf("after unsuspend: %v", err)
	}
}

func TestRemove(t *testing.T) {
	svc, ctx := newSvc(t)
	tw, _ := svc.Create(ctx, 1, "remove me", 0, nil)
	if err := svc.Remove(ctx, tw.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, 1, tw.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after remove: %v", err)
	}
	if err := svc.Remove(ctx, tw.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove twice: %v", err)
	}
}
