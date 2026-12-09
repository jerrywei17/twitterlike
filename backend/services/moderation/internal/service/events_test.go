package service

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
)

func resolvedEvents(t *testing.T, svc *Service) []*eventsv1.ReportCaseResolved {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(), `SELECT key, topic, payload FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*eventsv1.ReportCaseResolved
	for rows.Next() {
		var key, payload []byte
		var topic string
		if err := rows.Scan(&key, &topic, &payload); err != nil {
			t.Fatal(err)
		}
		ev := &eventsv1.ReportCaseResolved{}
		if err := proto.Unmarshal(payload, ev); err != nil {
			t.Fatal(err)
		}
		if topic != TopicModerationEvents || string(key) != strconv.FormatInt(ev.GetUserId(), 10) {
			t.Errorf("topic %q key %q for user %d", topic, key, ev.GetUserId())
		}
		out = append(out, ev)
	}
	return out
}

func TestResolveEvents(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()
	report := func(reporter, tweet int64) {
		t.Helper()
		if err := svc.ReportTweet(ctx, reporter, tweet, spam, ""); err != nil {
			t.Fatal(err)
		}
	}
	report(5, 100)
	report(6, 100)
	report(5, 101)
	report(6, 102)
	if err := svc.ReportUser(ctx, 7, 1, spam, ""); err != nil {
		t.Fatal(err)
	}
	cases := map[int64]Case{}
	var userCase int64
	for _, c := range list(t, svc, open) {
		cases[c.TweetID] = c
		if c.TweetID == 0 {
			userCase = c.ID
		}
	}

	// 不處置：告知檢舉者，不告知被檢舉者
	if _, err := svc.Resolve(ctx, 77, cases[102].ID, modv1.ModerationAction_MODERATION_ACTION_DISMISS); err != nil {
		t.Fatal(err)
	}
	evs := resolvedEvents(t, svc)
	if len(evs) != 1 {
		t.Fatalf("dismiss events = %d", len(evs))
	}
	if e := evs[0]; e.GetCaseId() != cases[102].ID || e.GetTweetId() != 102 || e.GetUserId() != 2 || e.GetNotifySubject() ||
		e.GetAction() != modv1.ModerationAction_MODERATION_ACTION_DISMISS || !slices.Equal(e.GetReporterIds(), []int64{6}) {
		t.Errorf("dismiss event = %v", e)
	}

	// 停權 1（從 100 的案件）：100 告知被檢舉者；101 與帳號案件一併結案，只告知檢舉者
	if _, err := svc.Resolve(ctx, 77, cases[100].ID, modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER); err != nil {
		t.Fatal(err)
	}
	evs = resolvedEvents(t, svc)[1:]
	byCase := map[int64]*eventsv1.ReportCaseResolved{}
	for _, e := range evs {
		byCase[e.GetCaseId()] = e
	}
	if len(evs) != 3 || len(byCase) != 3 {
		t.Fatalf("suspend events = %v", evs)
	}
	main := byCase[cases[100].ID]
	if !main.GetNotifySubject() || !slices.Equal(main.GetReporterIds(), []int64{5, 6}) || main.GetTweetText() != "bad" ||
		main.GetAction() != modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER {
		t.Errorf("main case event = %v", main)
	}
	if e := byCase[cases[101].ID]; e.GetNotifySubject() || !slices.Equal(e.GetReporterIds(), []int64{5}) || e.GetTweetId() != 101 {
		t.Errorf("other tweet case event = %v", e)
	}
	if e := byCase[userCase]; e.GetNotifySubject() || !slices.Equal(e.GetReporterIds(), []int64{7}) || e.GetTweetId() != 0 {
		t.Errorf("user case event = %v", e)
	}
}
