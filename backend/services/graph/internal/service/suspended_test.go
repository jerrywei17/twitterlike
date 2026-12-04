package service

import (
	"slices"
	"testing"
)

// 停權的帳號不出現在追蹤清單、追蹤請求與推薦中；解除停權後恢復。
func TestSuspendedUsersHidden(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4, 5)
	for _, p := range [][2]int64{{1, 2}, {2, 1}, {3, 1}, {1, 3}, {2, 4}} {
		if err := svc.Follow(ctx, p[0], p[1]); err != nil {
			t.Fatalf("follow %v: %v", p, err)
		}
	}
	if err := svc.UpdatePrivacy(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if requested, err := svc.FollowOrRequest(ctx, 5, 1); err != nil || !requested {
		t.Fatalf("request = %v, %v", requested, err)
	}

	type snapshot struct{ followers, following, requests, suggested []int64 }
	snap := func() snapshot {
		t.Helper()
		var s snapshot
		page := func(p Page, err error) []int64 {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			return p.UserIDs
		}
		s.followers = page(svc.ListFollowers(ctx, 1, 1, 0, ""))
		s.following = page(svc.ListFollowing(ctx, 1, 1, 0, ""))
		s.requests = page(svc.ListFollowRequests(ctx, 1, 0, ""))
		sgs, err := svc.Suggest(ctx, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, sg := range sgs {
			s.suggested = append(s.suggested, sg.UserID)
		}
		return s
	}
	equal := func(a, b snapshot) bool {
		return slices.Equal(a.followers, b.followers) && slices.Equal(a.following, b.following) &&
			slices.Equal(a.requests, b.requests) && slices.Equal(a.suggested, b.suggested)
	}

	before := snap()
	want := snapshot{followers: []int64{3, 2}, following: []int64{3, 2}, requests: []int64{5}, suggested: []int64{4}}
	if !equal(before, want) {
		t.Fatalf("before = %+v, want %+v", before, want)
	}

	for _, u := range []int64{2, 4, 5} {
		if err := svc.SetSuspended(ctx, u, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.SetSuspended(ctx, 2, true); err != nil { // 重送
		t.Fatal(err)
	}
	if got, want := snap(), (snapshot{followers: []int64{3}, following: []int64{3}}); !equal(got, want) {
		t.Errorf("suspended = %+v, want %+v", got, want)
	}

	for _, u := range []int64{2, 4, 5} {
		if err := svc.SetSuspended(ctx, u, false); err != nil {
			t.Fatal(err)
		}
	}
	if got := snap(); !equal(got, before) {
		t.Errorf("unsuspended = %+v, want %+v", got, before)
	}
}
