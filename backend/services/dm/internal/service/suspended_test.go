package service

import (
	"context"
	"slices"
	"testing"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
)

// 對方停權：對話不出現在列表與未讀數中，也不能傳訊息給他；解除停權後恢復。
func TestSuspendedPeer(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	g.set(&g.follows, 2, 1, true)
	g.set(&g.follows, 3, 1, true)
	g.set(&g.follows, 1, 2, true)
	g.set(&g.follows, 1, 3, true)
	for _, p := range [][2]int64{{1, 2}, {2, 1}, {3, 1}} {
		if _, err := svc.Send(ctx, p[0], p[1], "hi", nil); err != nil {
			t.Fatal(err)
		}
	}
	state := func() ([]int64, int64) {
		t.Helper()
		page, err := svc.Conversations(ctx, 1, false, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var peers []int64
		for _, c := range page.Conversations {
			peers = append(peers, c.PeerID)
		}
		n, err := svc.UnreadConversations(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return peers, n
	}
	if peers, n := state(); !slices.Equal(peers, []int64{3, 2}) || n != 2 {
		t.Fatalf("before: peers = %v, unread = %d", peers, n)
	}

	if err := svc.SetSuspended(ctx, 3, true); err != nil {
		t.Fatal(err)
	}
	if peers, n := state(); !slices.Equal(peers, []int64{2}) || n != 1 {
		t.Errorf("suspended: peers = %v, unread = %d; want [2], 1", peers, n)
	}
	if _, err := svc.Send(ctx, 1, 3, "x", nil); deniedReason(err) != dmv1.DmDeniedReason_DM_DENIED_REASON_SUSPENDED {
		t.Errorf("send to suspended: %v", err)
	}

	if err := svc.SetSuspended(ctx, 3, false); err != nil {
		t.Fatal(err)
	}
	if peers, n := state(); !slices.Equal(peers, []int64{3, 2}) || n != 2 {
		t.Errorf("unsuspended: peers = %v, unread = %d", peers, n)
	}
	if _, err := svc.Send(ctx, 1, 3, "x", nil); err != nil {
		t.Errorf("send after unsuspend: %v", err)
	}
}
