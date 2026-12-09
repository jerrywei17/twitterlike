package service

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
)

// fakeDMs：使用者 1 與 2 的對話。500 是 2 傳給 1（附 2 張圖）、501 是 1 傳給 2、502 是 2 傳給 1 但已收回。
type fakeDMs struct{}

// 群組 70 的成員是 1、2、3：600 是 2 傳的訊息、601 是系統訊息。
func (fakeDMs) GetDirectMessage(ctx context.Context, req *dmv1.GetDirectMessageRequest) (*dmv1.GetDirectMessageResponse, error) {
	viewer, _ := authctx.UserID(ctx)
	if req.GetGroupId() != 0 {
		if req.GetGroupId() != 70 || viewer < 1 || viewer > 3 {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("no group"))
		}
		switch req.GetMessageId() {
		case 600:
			return &dmv1.GetDirectMessageResponse{Message: &dmv1.DirectMessage{Id: 600, SenderId: 2, GroupId: 70, Text: "群組騷擾"}}, nil
		case 601:
			return &dmv1.GetDirectMessageResponse{Message: &dmv1.DirectMessage{
				Id: 601, SenderId: 2, GroupId: 70, GroupEvent: &dmv1.GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_RENAMED},
			}}, nil
		}
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no message"))
	}
	pair := map[int64]bool{viewer: true, req.GetPeerUserId(): true}
	if !pair[1] || !pair[2] {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no message"))
	}
	switch req.GetMessageId() {
	case 500:
		return &dmv1.GetDirectMessageResponse{Message: &dmv1.DirectMessage{
			Id: 500, SenderId: 2, RecipientId: 1, Text: "滾開", Media: []*dmv1.DirectMessageMedia{{MediaId: 1}, {MediaId: 2}},
		}}, nil
	case 501:
		return &dmv1.GetDirectMessageResponse{Message: &dmv1.DirectMessage{Id: 501, SenderId: 1, RecipientId: 2, Text: "hi"}}, nil
	case 502:
		return &dmv1.GetDirectMessageResponse{Message: &dmv1.DirectMessage{Id: 502, SenderId: 2, RecipientId: 1, UnsendTime: timestamppb.Now()}}, nil
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no message"))
}

func TestReportDirectMessage(t *testing.T) {
	svc, _, acc := newTest(t)
	ctx := context.Background()

	for _, tc := range []struct {
		name           string
		reporter, peer int64
		msg            int64
		want           error
	}{
		{"own message", 1, 2, 501, ErrInvalidArgument},
		{"unsent", 1, 2, 502, ErrNotFound},
		{"not a participant", 3, 2, 500, ErrNotFound},
		{"missing", 1, 2, 999, ErrNotFound},
		{"self as peer", 1, 1, 500, ErrInvalidArgument},
	} {
		if err := svc.ReportDirectMessage(ctx, tc.reporter, tc.peer, tc.msg, spam, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	// 重複檢舉同一則：同一個案件、同一筆檢舉
	for range 2 {
		if err := svc.ReportDirectMessage(ctx, 1, 2, 500, abuse, "一直騷擾我"); err != nil {
			t.Fatal(err)
		}
	}
	// 同一個傳送者的帳號案件與私訊案件分開
	if err := svc.ReportUser(ctx, 1, 2, abuse, ""); err != nil {
		t.Fatal(err)
	}
	cases := list(t, svc, open)
	if len(cases) != 2 {
		t.Fatalf("cases = %d", len(cases))
	}
	var c Case
	for _, x := range cases {
		if x.DmMessageID != 0 {
			c = x
		}
	}
	if c.DmMessageID != 500 || c.UserID != 2 || c.TweetID != 0 || c.MessageText != "滾開" || c.MessageImageCount != 2 || c.ReportCount != 1 {
		t.Fatalf("dm case = %+v", c.Case)
	}

	// 私訊案件不能「移除貼文」；停權傳送者時一併結案
	if _, err := svc.Resolve(ctx, 99, c.ID, modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("remove tweet on dm case: %v", err)
	}
	got, err := svc.Resolve(ctx, 99, c.ID, modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER)
	if err != nil || got.Status != int16(done) || !acc.suspended[2] {
		t.Fatalf("suspend: %+v, %v", got.Case, err)
	}
	if n := len(list(t, svc, open)); n != 0 {
		t.Errorf("open cases after suspend = %d", n)
	}
	acts, err := svc.ListActions(ctx, 2, 10, "")
	if err != nil || len(acts.Actions) != 1 || acts.Actions[0].DmMessageID != 500 || acts.Actions[0].MessageText != "滾開" {
		t.Errorf("actions = %+v, %v", acts.Actions, err)
	}
}

func TestReportGroupMessage(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name            string
		reporter, group int64
		msg             int64
		want            error
	}{
		{"own message", 2, 70, 600, ErrInvalidArgument},
		{"system message", 1, 70, 601, ErrNotFound},
		{"not a member", 4, 70, 600, ErrNotFound},
		{"invalid group", 1, 0, 600, ErrInvalidArgument},
	} {
		if err := svc.ReportGroupMessage(ctx, tc.reporter, tc.group, tc.msg, spam, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	// 兩位成員檢舉同一則：同一個案件
	for _, reporter := range []int64{1, 3} {
		if err := svc.ReportGroupMessage(ctx, reporter, 70, 600, abuse, ""); err != nil {
			t.Fatal(err)
		}
	}
	cases := list(t, svc, open)
	if len(cases) != 1 || cases[0].DmMessageID != 600 || cases[0].UserID != 2 || cases[0].MessageText != "群組騷擾" || cases[0].ReportCount != 2 {
		t.Fatalf("cases = %+v", cases)
	}
}
