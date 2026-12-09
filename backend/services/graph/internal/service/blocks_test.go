package service

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestBlock(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3)
	_ = svc.Follow(ctx, 1, 2)
	_ = svc.Follow(ctx, 2, 1)
	_ = svc.Follow(ctx, 3, 1)

	if err := svc.Block(ctx, 1, 1); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("block self: %v", err)
	}
	if err := svc.Block(ctx, 1, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("block unknown: %v", err)
	}
	before := len(events(t, svc))
	for range 2 { // 冪等
		if err := svc.Block(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	if got := events(t, svc)[before:]; !slices.Equal(got, []string{
		"twitterlike.events.v1.UserUnfollowed", "twitterlike.events.v1.UserUnfollowed", "twitterlike.events.v1.UserBlocked",
	}) {
		t.Errorf("events = %v", got)
	}
	if c := counts(t, svc, 1); c != (Counts{Followers: 1, Following: 0}) {
		t.Errorf("counts(1) = %+v", c)
	}
	if c := counts(t, svc, 2); c != (Counts{}) {
		t.Errorf("counts(2) = %+v", c)
	}
	for _, p := range [][2]int64{{1, 2}, {2, 1}} {
		if err := svc.Follow(ctx, p[0], p[1]); !errors.Is(err, ErrBlocked) {
			t.Errorf("follow %v after block: %v", p, err)
		}
	}
	rs, _ := svc.GetRelationships(ctx, 2, []int64{1, 3})
	if !rs[0].BlockedBy || rs[0].Blocking || rs[1].BlockedBy {
		t.Errorf("relationships = %+v", rs)
	}
	p, _ := svc.ListBlocked(ctx, 1, 0, "")
	if !slices.Equal(p.UserIDs, []int64{2}) {
		t.Errorf("blocked = %v", p.UserIDs)
	}

	if err := svc.Unblock(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	if rs, _ := svc.GetRelationships(ctx, 1, []int64{2}); rs[0].Blocking || rs[0].Following {
		t.Errorf("after unblock = %+v (follow must not come back)", rs[0])
	}
	if err := svc.Follow(ctx, 2, 1); err != nil {
		t.Errorf("follow after unblock: %v", err)
	}
}

func TestMuteAndFilterHidden(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4, 5)
	_ = svc.Follow(ctx, 1, 2)
	if err := svc.Mute(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	if rs, _ := svc.GetRelationships(ctx, 1, []int64{2}); !rs[0].Muting || !rs[0].Following {
		t.Errorf("mute must keep following: %+v", rs[0])
	}
	_ = svc.Block(ctx, 1, 3)
	_ = svc.Block(ctx, 4, 1)
	hidden, err := svc.FilterHidden(ctx, 1, []int64{2, 3, 4, 5})
	slices.Sort(hidden)
	if err != nil || !slices.Equal(hidden, []int64{2, 3, 4}) {
		t.Errorf("hidden = %v, %v", hidden, err)
	}
	// 靜音是單向且私密的：對 2 而言 1 沒有被隱藏
	if h, _ := svc.FilterHidden(ctx, 2, []int64{1}); len(h) != 0 {
		t.Errorf("hidden for muted user = %v", h)
	}
	_ = svc.Unmute(ctx, 1, 2)
	if p, _ := svc.ListMuted(ctx, 1, 0, ""); len(p.UserIDs) != 0 {
		t.Errorf("muted after unmute = %v", p.UserIDs)
	}

	// 帳號刪除時一併清除
	_ = svc.Mute(ctx, 5, 1)
	if err := pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error { return svc.DeleteUser(ctx, tx, 1) }); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = svc.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM blocks) + (SELECT count(*) FROM mutes)`).Scan(&left)
	if left != 0 {
		t.Errorf("rows left = %d", left)
	}
}

// 封鎖與追蹤同時發生時，不能在封鎖後留下追蹤關係。
func TestConcurrentFollowAndBlock(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	for range 20 {
		var wg sync.WaitGroup
		wg.Go(func() { _ = svc.Follow(ctx, 2, 1) })
		wg.Go(func() { _ = svc.Block(ctx, 1, 2) })
		wg.Wait()
		if rs, _ := svc.GetRelationships(ctx, 2, []int64{1}); rs[0].Following {
			t.Fatal("follow survived block")
		}
		if c := counts(t, svc, 1); c.Followers != 0 {
			t.Fatalf("counts = %+v", c)
		}
		_ = svc.Unblock(ctx, 1, 2)
	}
}
