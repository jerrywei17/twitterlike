package service

import (
	"context"
	"errors"
	"testing"

	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
)

func TestListActions(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()
	for _, id := range []int64{100, 102} {
		if err := svc.ReportTweet(ctx, 5, id, spam, ""); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[int64]int64{}
	for _, c := range list(t, svc, open) {
		cases[c.TweetID] = c.ID
	}

	// 解除停權不能用來處理案件
	if _, err := svc.Resolve(ctx, 77, cases[100], modv1.ModerationAction_MODERATION_ACTION_UNSUSPEND_USER); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("resolve with unsuspend: %v", err)
	}
	if _, err := svc.Resolve(ctx, 77, cases[102], modv1.ModerationAction_MODERATION_ACTION_DISMISS); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, 78, cases[100], modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER); err != nil {
		t.Fatal(err)
	}
	if err := svc.Unsuspend(ctx, 77, 1); err != nil {
		t.Fatal(err)
	}

	type row struct {
		admin, user, tweet int64
		action             modv1.ModerationAction
		text               string
		hasCase            bool
	}
	get := func(user int64, size int32, token string) ([]row, string) {
		t.Helper()
		p, err := svc.ListActions(ctx, user, size, token)
		if err != nil {
			t.Fatal(err)
		}
		var out []row
		for _, a := range p.Actions {
			out = append(out, row{a.AdminID, a.UserID, a.TweetID, modv1.ModerationAction(a.Action), a.TweetText, a.CaseID != 0})
		}
		return out, p.Next
	}
	unsuspend := row{77, 1, 0, modv1.ModerationAction_MODERATION_ACTION_UNSUSPEND_USER, "", false}
	suspend := row{78, 1, 100, modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER, "bad", true}
	dismiss := row{77, 2, 102, modv1.ModerationAction_MODERATION_ACTION_DISMISS, "bad", true}

	all, next := get(0, 0, "")
	if len(all) != 3 || all[0] != unsuspend || all[1] != suspend || all[2] != dismiss || next != "" {
		t.Errorf("all = %+v next %q", all, next)
	}
	// 分頁
	first, next := get(0, 2, "")
	rest, last := get(0, 2, next)
	if len(first) != 2 || len(rest) != 1 || rest[0] != dismiss || last != "" {
		t.Errorf("pages = %+v / %+v", first, rest)
	}
	// 只看帳號 2
	if only, _ := get(2, 0, ""); len(only) != 1 || only[0] != dismiss {
		t.Errorf("user 2 = %+v", only)
	}
	// 帳號刪除後案件移除，紀錄保留（沒有貼文文字）
	if err := svc.DeleteUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if only, _ := get(2, 0, ""); len(only) != 1 || only[0].text != "" || only[0].action != dismiss.action {
		t.Errorf("after delete = %+v", only)
	}

	for name, args := range map[string]struct {
		user  int64
		size  int32
		token string
	}{"size": {0, 51, ""}, "negative user": {-1, 0, ""}, "token": {0, 0, "bad"}} {
		if _, err := svc.ListActions(ctx, args.user, args.size, args.token); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
