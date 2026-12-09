package service

import (
	"context"
	"errors"
	"testing"
	"time"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
)

// follow 讓 users 都追蹤 target（target 因此可以直接傳訊息給他們、把他們加進群組）。
func follow(g *fakeGraph, target int64, users ...int64) {
	for _, u := range users {
		g.set(&g.follows, u, target, true)
	}
}

func eventTypes(msgs []Message) []dmv1.GroupEventType {
	var out []dmv1.GroupEventType
	for _, m := range msgs {
		if m.Event != nil {
			out = append(out, m.Event.Type)
		}
	}
	return out
}

func TestCreateGroupValidation(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	follow(g, 1, 2, 3)

	for name, tc := range map[string]struct {
		members []int64
		name    string
	}{
		"too few":   {[]int64{2}, ""},
		"duplicate": {[]int64{2, 2}, ""},
		"self":      {[]int64{1, 2}, ""},
		"long name": {[]int64{2, 3}, string(make([]rune, MaxGroupNameLength+1))},
	} {
		if _, err := svc.CreateGroup(ctx, 1, tc.members, tc.name); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 4 沒有追蹤 1：不能加（只能以訊息請求傳送的不行）
	var denied *AddDeniedError
	if _, err := svc.CreateGroup(ctx, 1, []int64{2, 4}, ""); !errors.As(err, &denied) || denied.UserID != 4 ||
		denied.Reason != dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED {
		t.Errorf("not followed: %v", err)
	}
	// 封鎖
	g.set(&g.blocks, 3, 1, true)
	if _, err := svc.CreateGroup(ctx, 1, []int64{2, 3}, ""); !errors.As(err, &denied) || denied.UserID != 3 ||
		denied.Reason != dmv1.DmDeniedReason_DM_DENIED_REASON_BLOCKED {
		t.Errorf("blocked: %v", err)
	}
}

func TestGroupLifecycle(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	follow(g, 1, 2, 3)
	follow(g, 2, 4)

	grp, err := svc.CreateGroup(ctx, 1, []int64{2, 3}, "週末爬山")
	if err != nil {
		t.Fatal(err)
	}
	if grp.Name != "週末爬山" || len(grp.Members) != 3 || grp.Members[0].UserID != 1 || !grp.Members[0].Admin || grp.Members[1].Admin {
		t.Fatalf("group = %+v", grp)
	}
	gid := grp.ID

	// 3 有一則 1 對 1 的對話，較早
	follow(g, 3, 5)
	if _, err := svc.Send(ctx, 3, 5, "早安", nil); err != nil {
		t.Fatal(err)
	}
	m1, err := svc.SendGroup(ctx, 2, gid, "大家好", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 3 的收件匣：群組在前（最新），未讀 1（系統訊息不算）；未讀對話數 1
	cp, err := svc.Conversations(ctx, 3, false, 0, "")
	if err != nil || len(cp.Conversations) != 2 || cp.Conversations[0].Group == nil || cp.Conversations[0].Group.ID != gid ||
		cp.Conversations[0].Unread != 1 || cp.Conversations[0].LastMessage.ID != m1.ID || cp.Conversations[1].PeerID != 5 {
		t.Fatalf("conversations = %+v, %v", cp.Conversations, err)
	}
	if n, _ := svc.UnreadConversations(ctx, 3); n != 1 {
		t.Errorf("unread = %d", n)
	}
	// 分頁：每頁一個，依序拿到群組、1 對 1
	p1, _ := svc.Conversations(ctx, 3, false, 1, "")
	p2, _ := svc.Conversations(ctx, 3, false, 1, p1.NextPageToken)
	if len(p1.Conversations) != 1 || p1.Conversations[0].Group == nil || len(p2.Conversations) != 1 || p2.Conversations[0].PeerID != 5 {
		t.Errorf("pages = %+v / %+v", p1.Conversations, p2.Conversations)
	}
	// 群組不在訊息請求中
	if rp, _ := svc.Conversations(ctx, 3, true, 0, ""); len(rp.Conversations) != 0 {
		t.Errorf("requests = %+v", rp.Conversations)
	}

	// 已讀：3 讀了，未讀歸零，其他人看得到 3 的已讀位置
	if err := svc.MarkGroupRead(ctx, 3, gid, 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.UnreadConversations(ctx, 3); n != 0 {
		t.Errorf("unread after read = %d", n)
	}
	gg, _ := svc.GetGroup(ctx, 1, gid)
	if gg.Members[2].UserID != 3 || gg.Members[2].LastReadID != m1.ID {
		t.Errorf("read position = %+v", gg.Members)
	}

	// 非成員：看不到、不能傳
	if _, err := svc.GetGroup(ctx, 4, gid); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("outsider get: %v", err)
	}
	if _, err := svc.SendGroup(ctx, 4, gid, "hi", nil); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("outsider send: %v", err)
	}
	if _, err := svc.GroupMessages(ctx, 4, gid, 0, ""); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("outsider list: %v", err)
	}

	// 2（不是管理員）加入 4：4 只看得到加入之後的訊息
	if _, err := svc.AddMembers(ctx, 2, gid, []int64{5}); err == nil {
		t.Error("2 cannot add 5 (5 doesn't follow 2)")
	}
	if grp, err = svc.AddMembers(ctx, 2, gid, []int64{4, 3}); err != nil || len(grp.Members) != 4 {
		t.Fatalf("add: %+v, %v", grp, err)
	}
	mp, err := svc.GroupMessages(ctx, 4, gid, 0, "")
	if err != nil || len(mp.Messages) != 1 || mp.Messages[0].Event == nil || mp.Messages[0].Event.Type != dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBERS_ADDED ||
		len(mp.Messages[0].Event.Targets) != 1 || mp.Messages[0].Event.Targets[0] != 4 || mp.Messages[0].SenderID != 2 {
		t.Fatalf("new member sees = %+v, %v", mp.Messages, err)
	}

	// 改名限管理員
	if _, err := svc.RenameGroup(ctx, 2, gid, "x"); !errors.Is(err, ErrNotGroupAdmin) {
		t.Errorf("rename by member: %v", err)
	}
	if grp, err = svc.RenameGroup(ctx, 1, gid, "爬山小隊"); err != nil || grp.Name != "爬山小隊" {
		t.Fatalf("rename: %+v, %v", grp, err)
	}
	// 移除限管理員；被移除的人看不到群組
	if _, err := svc.RemoveMember(ctx, 2, gid, 4); !errors.Is(err, ErrNotGroupAdmin) {
		t.Errorf("remove by member: %v", err)
	}
	if grp, err = svc.RemoveMember(ctx, 1, gid, 4); err != nil || len(grp.Members) != 3 {
		t.Fatalf("remove: %+v, %v", grp, err)
	}
	if cp, _ := svc.Conversations(ctx, 4, false, 0, ""); len(cp.Conversations) != 0 {
		t.Errorf("removed member still sees %+v", cp.Conversations)
	}
	// 管理員：1 設 2 為管理員後退出；2 再退出，沒有管理員了，最早加入的 3 自動成為管理員
	if _, err := svc.SetAdmin(ctx, 1, gid, 1, false); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("revoke self: %v", err)
	}
	if _, err := svc.SetAdmin(ctx, 1, gid, 2, true); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{1, 2} {
		if err := svc.LeaveGroup(ctx, u, gid); err != nil {
			t.Fatal(err)
		}
	}
	grp, err = svc.GetGroup(ctx, 3, gid)
	if err != nil || len(grp.Members) != 1 || !grp.Members[0].Admin {
		t.Fatalf("after leaving = %+v, %v", grp, err)
	}
	mp, _ = svc.GroupMessages(ctx, 3, gid, 0, "")
	want := []dmv1.GroupEventType{
		dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_GRANTED, // 自動指定 3（最新在前）
		dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBER_LEFT,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBER_LEFT,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_GRANTED,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBER_REMOVED,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_RENAMED,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBERS_ADDED,
		dmv1.GroupEventType_GROUP_EVENT_TYPE_CREATED,
	}
	if got := eventTypes(mp.Messages); len(got) != len(want) {
		t.Errorf("events = %v", got)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("events = %v, want %v", got, want)
				break
			}
		}
	}
	if mp.Messages[0].SenderID != 0 || mp.Messages[0].Event.Targets[0] != 3 {
		t.Errorf("auto admin = %+v", mp.Messages[0])
	}
	// 最後一位退出：群組刪除；再退出一次不是錯誤
	if err := svc.LeaveGroup(ctx, 3, gid); err != nil {
		t.Fatal(err)
	}
	if err := svc.LeaveGroup(ctx, 3, gid); err != nil {
		t.Errorf("leave twice: %v", err)
	}
	if _, err := svc.GetGroup(ctx, 3, gid); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("deleted group: %v", err)
	}
}

func TestGroupFull(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	var others []int64
	for u := int64(2); u <= MaxGroupMembers; u++ {
		others = append(others, u)
	}
	follow(g, 1, append(others, 100)...)
	if _, err := svc.CreateGroup(ctx, 1, append(others, 100), ""); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("51 members: %v", err)
	}
	grp, err := svc.CreateGroup(ctx, 1, others, "")
	if err != nil || len(grp.Members) != MaxGroupMembers {
		t.Fatalf("50 members: %d, %v", len(grp.Members), err)
	}
	if _, err := svc.AddMembers(ctx, 1, grp.ID, []int64{100}); !errors.Is(err, ErrGroupFull) {
		t.Errorf("full: %v", err)
	}
}

func TestGroupMedia(t *testing.T) {
	svc, g, _ := newTest(t)
	ctx := context.Background()
	media := &fakeMedia{}
	svc.WithMedia(media)
	media.add(1, 1, mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY, time.Now())
	follow(g, 1, 2, 3)
	grp, err := svc.CreateGroup(ctx, 1, []int64{2, 3}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendGroup(ctx, 1, grp.ID, "", []MediaInput{{MediaID: 1, AltText: "貓"}}); err != nil {
		t.Fatal(err)
	}
	mp, _ := svc.GroupMessages(ctx, 2, grp.ID, 0, "")
	if len(mp.Messages[0].Media) != 1 || mp.Messages[0].Media[0].AltText != "貓" || mp.Messages[0].Media[0].URL == "" {
		t.Errorf("media = %+v", mp.Messages[0])
	}
	// 同一張圖不能再用在群組或一對一的訊息
	if _, err := svc.SendGroup(ctx, 1, grp.ID, "", []MediaInput{{MediaID: 1}}); !errors.Is(err, ErrMediaNotUsable) {
		t.Errorf("reuse in group: %v", err)
	}
	if _, err := svc.Send(ctx, 1, 2, "", []MediaInput{{MediaID: 1}}); !errors.Is(err, ErrMediaNotUsable) {
		t.Errorf("reuse in direct: %v", err)
	}
}

func TestGroupWatchInbox(t *testing.T) {
	svc, g, pool := newTest(t)
	follow(g, 1, 2, 3)
	l := NewListener(pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()
	waitListening(t, pool)
	states := make(chan InboxState, 20)
	go func() {
		_ = svc.WatchInbox(ctx, l, live.WatchConfig{}, 3, func(s InboxState) error { states <- s; return nil })
	}()
	waitFor := func(what string, ok func(InboxState) bool) InboxState {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case s := <-states:
				if ok(s) {
					return s
				}
			case <-deadline:
				t.Fatalf("timeout waiting for %s", what)
				return InboxState{}
			}
		}
	}
	waitFor("initial", func(InboxState) bool { return true })
	grp, err := svc.CreateGroup(ctx, 1, []int64{2, 3}, "")
	if err != nil {
		t.Fatal(err)
	}
	created := waitFor("created", func(s InboxState) bool { return s.LatestMessageID != 0 })
	m, err := svc.SendGroup(ctx, 2, grp.ID, "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor("message", func(s InboxState) bool { return s.LatestMessageID == m.ID && s.UnreadConversations == 1 })
	// 其他成員已讀：read_version 改變
	if err := svc.MarkGroupRead(ctx, 1, grp.ID, 0); err != nil {
		t.Fatal(err)
	}
	waitFor("peer read", func(s InboxState) bool { return s.ReadVersion > created.ReadVersion })
	// 被移除：change_version 改變
	if _, err := svc.RemoveMember(ctx, 1, grp.ID, 3); err != nil {
		t.Fatal(err)
	}
	waitFor("removed", func(s InboxState) bool { return s.UnreadConversations == 0 && s.ChangeVersion > created.ChangeVersion })
}
