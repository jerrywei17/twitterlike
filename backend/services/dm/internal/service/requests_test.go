package service

import (
	"context"
	"errors"
	"testing"
	"time"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

func TestMessageRequests(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()
	media := &fakeMedia{}
	svc.WithMedia(media)
	media.add(1, 1, mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY, time.Now())
	media.add(2, 1, mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY, time.Now())

	list := func(user int64, requests bool) []int64 {
		t.Helper()
		p, err := svc.Conversations(ctx, user, requests, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var peers []int64
		for _, c := range p.Conversations {
			peers = append(peers, c.PeerID)
		}
		return peers
	}
	state := func(viewer, peer int64) MessagePage {
		t.Helper()
		p, err := svc.Messages(ctx, viewer, peer, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 2 沒有追蹤 1：傳之前就知道會是請求
	if p := state(1, 2); p.RequestState != dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_SENT {
		t.Errorf("before first message = %+v", p)
	}
	// 1 的訊息成為 2 的訊息請求（預設接受請求）
	if _, err := svc.Send(ctx, 1, 2, "你好，可以聊聊嗎？", nil); err != nil {
		t.Fatal(err)
	}
	// 請求不能附加圖片
	if _, err := svc.Send(ctx, 1, 2, "", []MediaInput{{MediaID: 1}}); !errors.Is(err, ErrRequestTextOnly) {
		t.Errorf("image in request: %v", err)
	}
	if got := list(2, false); len(got) != 0 {
		t.Errorf("2's inbox = %v", got)
	}
	if got := list(2, true); len(got) != 1 || got[0] != 1 {
		t.Errorf("2's requests = %v", got)
	}
	if got := list(1, false); len(got) != 1 { // 傳送者的收件匣
		t.Errorf("1's inbox = %v", got)
	}
	if n, _ := svc.UnreadConversations(ctx, 2); n != 0 {
		t.Errorf("unread with only a request = %d", n)
	}
	if n, _ := svc.Requests(ctx, 2); n != 1 {
		t.Errorf("requests = %d", n)
	}
	// 2 讀了請求：1 仍看不到已讀
	if err := svc.MarkRead(ctx, 2, 1, 0); err != nil {
		t.Fatal(err)
	}
	if p := state(1, 2); p.RequestState != dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_SENT || p.PeerLastReadID != 0 || p.DeniedReason != 0 {
		t.Errorf("sender view = %+v", p)
	}
	if p := state(2, 1); p.RequestState != dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_RECEIVED || p.DeniedReason != 0 {
		t.Errorf("recipient view = %+v", p)
	}

	// 接受：移到收件匣，1 看得到已讀，之後可以傳圖片
	for range 2 {
		if err := svc.AcceptRequest(ctx, 2, 1); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(2, false); len(got) != 1 || len(list(2, true)) != 0 {
		t.Errorf("after accept: inbox %v, requests %v", got, list(2, true))
	}
	if p := state(1, 2); p.RequestState != dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_NONE || p.PeerLastReadID == 0 {
		t.Errorf("sender view after accept = %+v", p)
	}
	if _, err := svc.Send(ctx, 1, 2, "", []MediaInput{{MediaID: 2}}); err != nil {
		t.Errorf("image after accept: %v", err)
	}
	if got := list(2, true); len(got) != 0 { // 接受後的訊息不會變回請求
		t.Errorf("requests after new message = %v", got)
	}

	// 回覆即接受
	if _, err := svc.Send(ctx, 3, 2, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, 2, 3, "hello", nil); err != nil {
		t.Fatal(err)
	}
	if got := list(2, true); len(got) != 0 {
		t.Errorf("requests after reply = %v", got)
	}

	// 刪除請求：消失；對方再傳時重新出現
	if _, err := svc.Send(ctx, 4, 2, "買東西嗎", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteConversation(ctx, 2, 4); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.Requests(ctx, 2); n != 0 {
		t.Errorf("requests after delete = %d", n)
	}
	if _, err := svc.Send(ctx, 4, 2, "真的不買嗎", nil); err != nil {
		t.Fatal(err)
	}
	if got := list(2, true); len(got) != 1 || got[0] != 4 {
		t.Errorf("requests after resend = %v", got)
	}

	// 關閉訊息請求：新的人不能傳，尚未接受的請求也不能再傳；已接受、已回覆的不受影響
	if st, _ := svc.GetSettings(ctx, 2); !st.AllowMessageRequests {
		t.Errorf("default settings = %+v", st)
	}
	if _, err := svc.UpdateSettings(ctx, 2, Settings{AllowMessageRequests: false}); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.GetSettings(ctx, 2); st.AllowMessageRequests {
		t.Errorf("settings not saved")
	}
	for _, from := range []int64{5, 4} {
		if _, err := svc.Send(ctx, from, 2, "x", nil); deniedReason(err) != dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED {
			t.Errorf("%d after disabling requests: %v", from, err)
		}
	}
	for _, from := range []int64{1, 3} {
		if _, err := svc.Send(ctx, from, 2, "x", nil); err != nil {
			t.Errorf("%d after disabling requests: %v", from, err)
		}
	}
	if got := list(2, true); len(got) != 1 { // 已收到的請求保留
		t.Errorf("requests kept = %v", got)
	}
	// 刪除帳號時清除設定
	if err := svc.DeleteUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.GetSettings(ctx, 2); !st.AllowMessageRequests {
		t.Errorf("settings after delete = %+v", st)
	}
}
