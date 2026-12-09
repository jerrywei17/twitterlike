package service

import (
	"errors"
	"slices"
	"testing"
)

func TestProtectedFollowRequests(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4)
	// 2 先追蹤 1，之後 1 改為受保護：既有追蹤者不受影響
	if err := svc.Follow(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdatePrivacy(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdatePrivacy(ctx, 1, true); err != nil { // 冪等：不再發出事件
		t.Fatal(err)
	}
	if ev := events(t, svc); slices.Index(ev, "twitterlike.events.v1.UserProtectionChanged") != len(ev)-1 ||
		len(slices.DeleteFunc(slices.Clone(ev), func(e string) bool { return e != "twitterlike.events.v1.UserProtectionChanged" })) != 1 {
		t.Fatalf("events = %v", ev)
	}

	// 3 追蹤 1：送出請求，不是追蹤
	req, err := svc.FollowOrRequest(ctx, 3, 1)
	if err != nil || !req {
		t.Fatalf("request = %v, %v", req, err)
	}
	if req, err := svc.FollowOrRequest(ctx, 3, 1); err != nil || !req { // 冪等
		t.Fatalf("again = %v, %v", req, err)
	}
	if c := counts(t, svc, 1); c.Followers != 1 {
		t.Fatalf("followers = %d, want 1", c.Followers)
	}
	// 已追蹤的 2 再追蹤：不送請求
	if req, err := svc.FollowOrRequest(ctx, 2, 1); err != nil || req {
		t.Fatalf("existing follower = %v, %v", req, err)
	}
	rs, _ := svc.GetRelationships(ctx, 3, []int64{1})
	if r := rs[0]; !r.Requested || r.Following || !r.Protected {
		t.Fatalf("3→1 = %+v", r)
	}
	rs, _ = svc.GetRelationships(ctx, 1, []int64{3})
	if !rs[0].RequestedBy {
		t.Fatalf("1←3 = %+v", rs[0])
	}

	// 清單：非追蹤者、未登入看不到；本人與追蹤者可以
	for _, viewer := range []int64{3, 0} {
		if _, err := svc.ListFollowers(ctx, viewer, 1, 0, ""); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d followers: %v", viewer, err)
		}
		if _, err := svc.ListFollowing(ctx, viewer, 1, 0, ""); !errors.Is(err, ErrProtected) {
			t.Errorf("viewer %d following: %v", viewer, err)
		}
	}
	for _, viewer := range []int64{1, 2} {
		if _, err := svc.ListFollowers(ctx, viewer, 1, 0, ""); err != nil {
			t.Errorf("viewer %d: %v", viewer, err)
		}
	}

	// 請求列表；核准
	p, err := svc.ListFollowRequests(ctx, 1, 0, "")
	if err != nil || !slices.Equal(p.UserIDs, []int64{3}) {
		t.Fatalf("requests = %v, %v", p.UserIDs, err)
	}
	if err := svc.AcceptFollowRequest(ctx, 1, 3); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptFollowRequest(ctx, 1, 3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accept twice: %v", err)
	}
	if c := counts(t, svc, 1); c.Followers != 2 {
		t.Fatalf("followers after accept = %d", c.Followers)
	}
	if ev := events(t, svc); ev[len(ev)-1] != "twitterlike.events.v1.UserFollowed" {
		t.Fatalf("last event = %v", ev[len(ev)-1])
	}

	// 4 送出請求後被拒絕；再送一次後取消（Unfollow）
	_, _ = svc.FollowOrRequest(ctx, 4, 1)
	if err := svc.DeclineFollowRequest(ctx, 1, 4); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListFollowRequests(ctx, 1, 0, ""); len(p.UserIDs) != 0 {
		t.Fatalf("after decline = %v", p.UserIDs)
	}
	_, _ = svc.FollowOrRequest(ctx, 4, 1)
	if err := svc.Unfollow(ctx, 4, 1); err != nil {
		t.Fatal(err)
	}
	if rs, _ := svc.GetRelationships(ctx, 4, []int64{1}); rs[0].Requested {
		t.Fatal("request not cancelled")
	}

	// 封鎖移除雙方的請求
	_, _ = svc.FollowOrRequest(ctx, 4, 1)
	if err := svc.Block(ctx, 1, 4); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListFollowRequests(ctx, 1, 0, ""); len(p.UserIDs) != 0 {
		t.Fatalf("after block = %v", p.UserIDs)
	}
}

func TestUnprotectAcceptsRequests(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3)
	if err := svc.UpdatePrivacy(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{2, 3} {
		if req, err := svc.FollowOrRequest(ctx, u, 1); err != nil || !req {
			t.Fatalf("%d: %v %v", u, req, err)
		}
	}
	if err := svc.UpdatePrivacy(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	if c := counts(t, svc, 1); c.Followers != 2 {
		t.Fatalf("followers = %d, want 2", c.Followers)
	}
	if p, _ := svc.ListFollowRequests(ctx, 1, 0, ""); len(p.UserIDs) != 0 {
		t.Fatalf("requests left = %v", p.UserIDs)
	}
	if p, _ := svc.IsProtected(ctx, 1); p {
		t.Fatal("still protected")
	}
	// 公開後追蹤直接生效
	if req, err := svc.FollowOrRequest(ctx, 3, 1); err != nil || req {
		t.Fatalf("follow public = %v, %v", req, err)
	}
}

func TestDeleteUserRemovesRequests(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	_ = svc.UpdatePrivacy(ctx, 1, true)
	_, _ = svc.FollowOrRequest(ctx, 2, 1)
	tx, err := svc.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(ctx, tx, 2); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListFollowRequests(ctx, 1, 0, ""); len(p.UserIDs) != 0 {
		t.Fatalf("requests left = %v", p.UserIDs)
	}
}
