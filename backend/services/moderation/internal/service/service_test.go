package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	authv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1"
	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/migrations"
)

// fakeTweets：tweets[id] = 作者；200 是 1 的貼文 100 的轉推。
type fakeTweets struct {
	mu      sync.Mutex
	authors map[int64]int64
	removed []int64
}

func (f *fakeTweets) GetTweet(_ context.Context, req *tweetv1.GetTweetRequest) (*tweetv1.GetTweetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.GetId() == 200 {
		return &tweetv1.GetTweetResponse{Tweet: &tweetv1.Tweet{Id: 200, AuthorId: 9, RetweetedTweet: &tweetv1.Tweet{Id: 100, AuthorId: 1, Text: "bad"}}}, nil
	}
	a, ok := f.authors[req.GetId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no tweet"))
	}
	return &tweetv1.GetTweetResponse{Tweet: &tweetv1.Tweet{Id: req.GetId(), AuthorId: a, Text: "bad"}}, nil
}

func (f *fakeTweets) RemoveTweet(_ context.Context, req *tweetv1.RemoveTweetRequest) (*tweetv1.RemoveTweetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.authors[req.GetId()]; !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no tweet"))
	}
	delete(f.authors, req.GetId())
	f.removed = append(f.removed, req.GetId())
	return &tweetv1.RemoveTweetResponse{}, nil
}

type fakeUsers struct{}

func (fakeUsers) GetProfile(_ context.Context, req *userv1.GetProfileRequest) (*userv1.GetProfileResponse, error) {
	if req.GetUserId() == 404 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no user"))
	}
	return &userv1.GetProfileResponse{Profile: &userv1.Profile{UserId: req.GetUserId()}}, nil
}

type fakeAccounts struct {
	mu        sync.Mutex
	suspended map[int64]bool
}

func (f *fakeAccounts) SuspendAccount(_ context.Context, req *authv1.SuspendAccountRequest) (*authv1.SuspendAccountResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.suspended[req.GetUserId()] = true
	return &authv1.SuspendAccountResponse{}, nil
}

func (f *fakeAccounts) UnsuspendAccount(_ context.Context, req *authv1.UnsuspendAccountRequest) (*authv1.UnsuspendAccountResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.GetUserId() == 404 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no account"))
	}
	delete(f.suspended, req.GetUserId())
	return &authv1.UnsuspendAccountResponse{}, nil
}

type seqIDs struct{ n atomic.Int64 }

func (s *seqIDs) Next() (int64, error) { return 1000 + s.n.Add(1), nil }

const (
	spam  = modv1.ReportReason_REPORT_REASON_SPAM
	abuse = modv1.ReportReason_REPORT_REASON_ABUSE
	open  = modv1.CaseStatus_CASE_STATUS_OPEN
	done  = modv1.CaseStatus_CASE_STATUS_RESOLVED
)

func newTest(t *testing.T) (*Service, *fakeTweets, *fakeAccounts) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	tw := &fakeTweets{authors: map[int64]int64{100: 1, 101: 1, 102: 2}}
	acc := &fakeAccounts{suspended: map[int64]bool{}}
	return New(pool, &seqIDs{}, tw, fakeUsers{}, acc, fakeDMs{}), tw, acc
}

func list(t *testing.T, svc *Service, st modv1.CaseStatus) []Case {
	t.Helper()
	p, err := svc.ListCases(context.Background(), st, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	return p.Cases
}

func TestReport(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()

	for _, tc := range []struct {
		name     string
		reporter int64
		tweet    int64
		reason   modv1.ReportReason
		comment  string
		want     error
	}{
		{"no reason", 5, 100, 0, "", ErrInvalidArgument},
		{"unknown reason", 5, 100, 99, "", ErrInvalidArgument},
		{"own tweet", 1, 100, spam, "", ErrInvalidArgument},
		{"own tweet via retweet", 1, 200, spam, "", ErrInvalidArgument},
		{"missing", 5, 999, spam, "", ErrNotFound},
		{"long comment", 5, 100, spam, string(make([]rune, 301)), ErrInvalidArgument},
	} {
		if err := svc.ReportTweet(ctx, tc.reporter, tc.tweet, tc.reason, tc.comment); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}

	// 兩人檢舉同一則（其中一人透過轉推、且重複檢舉）→ 一個案件、2 筆檢舉
	if err := svc.ReportTweet(ctx, 5, 100, spam, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportTweet(ctx, 6, 200, spam, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportTweet(ctx, 6, 100, abuse, "  mean  "); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportUser(ctx, 5, 2, spam, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportUser(ctx, 5, 5, spam, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("report self: %v", err)
	}
	if err := svc.ReportUser(ctx, 5, 404, spam, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("report missing user: %v", err)
	}

	cs := list(t, svc, open)
	if len(cs) != 2 {
		t.Fatalf("cases = %d, want 2", len(cs))
	}
	// 最近被檢舉的在前：帳號案件
	if cs[0].TweetID != 0 || cs[0].UserID != 2 || cs[1].TweetID != 100 || cs[1].UserID != 1 {
		t.Fatalf("order = %+v", cs)
	}
	c := cs[1]
	if c.ReportCount != 2 || c.TweetText != "bad" || len(c.Recent) != 2 {
		t.Fatalf("case = %+v", c)
	}
	if r := c.Recent[0]; r.ReporterID != 6 || r.Reason != int16(abuse) || r.Comment != "mean" {
		t.Errorf("latest report = %+v", r)
	}
}

func TestResolve(t *testing.T) {
	svc, tw, acc := newTest(t)
	ctx := context.Background()
	for _, id := range []int64{100, 101, 102} {
		if err := svc.ReportTweet(ctx, 5, id, spam, ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = svc.ReportUser(ctx, 5, 1, spam, "")
	byTweet := map[int64]int64{}
	var userCase int64
	for _, c := range list(t, svc, open) {
		if c.TweetID == 0 {
			userCase = c.ID
		}
		byTweet[c.TweetID] = c.ID
	}

	if _, err := svc.Resolve(ctx, 77, userCase, modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("remove tweet on user case: %v", err)
	}
	if _, err := svc.Resolve(ctx, 77, 1, modv1.ModerationAction_MODERATION_ACTION_DISMISS); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing case: %v", err)
	}

	// 移除 102
	c, err := svc.Resolve(ctx, 77, byTweet[102], modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET)
	if err != nil || c.Status != int16(done) || c.ResolvedBy != 77 || len(tw.removed) != 1 || tw.removed[0] != 102 {
		t.Fatalf("remove: %+v %v %v", c, err, tw.removed)
	}
	if _, err := svc.Resolve(ctx, 77, byTweet[102], modv1.ModerationAction_MODERATION_ACTION_DISMISS); !errors.Is(err, ErrCaseResolved) {
		t.Errorf("resolve twice: %v", err)
	}

	// 停權 1：其餘 1 的案件（100、101、帳號）一併結案
	if _, err := svc.Resolve(ctx, 77, byTweet[100], modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER); err != nil {
		t.Fatal(err)
	}
	if !acc.suspended[1] {
		t.Error("user 1 not suspended")
	}
	if n := len(list(t, svc, open)); n != 0 {
		t.Errorf("open cases = %d, want 0", n)
	}
	resolved := list(t, svc, done)
	if len(resolved) != 4 {
		t.Fatalf("resolved = %d", len(resolved))
	}

	// 結案後再被檢舉：開新案件
	if err := svc.ReportTweet(ctx, 6, 101, spam, ""); err != nil {
		t.Fatal(err)
	}
	if n := len(list(t, svc, open)); n != 1 {
		t.Errorf("open after re-report = %d", n)
	}

	if err := svc.Unsuspend(ctx, 77, 1); err != nil || acc.suspended[1] {
		t.Errorf("unsuspend: %v", err)
	}
	if err := svc.Unsuspend(ctx, 77, 404); !errors.Is(err, ErrNotFound) {
		t.Errorf("unsuspend missing: %v", err)
	}
}

func TestPaging(t *testing.T) {
	svc, tw, _ := newTest(t)
	ctx := context.Background()
	for i := range int64(5) {
		tw.authors[300+i] = 1
		if err := svc.ReportTweet(ctx, 5, 300+i, spam, ""); err != nil {
			t.Fatal(err)
		}
	}
	var got []int64
	token := ""
	for {
		p, err := svc.ListCases(ctx, open, 2, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Cases {
			got = append(got, c.TweetID)
		}
		if p.Next == "" {
			break
		}
		token = p.Next
	}
	if len(got) != 5 || got[0] != 304 || got[4] != 300 {
		t.Errorf("paged = %v", got)
	}
	if _, err := svc.ListCases(ctx, done, 2, token); !errors.Is(err, ErrInvalidArgument) && token != "" {
		t.Errorf("token of other status accepted: %v", err)
	}
}

func TestDeleteUser(t *testing.T) {
	svc, _, _ := newTest(t)
	ctx := context.Background()
	_ = svc.ReportTweet(ctx, 5, 100, spam, "") // 只有 5 檢舉
	_ = svc.ReportTweet(ctx, 5, 102, spam, "")
	_ = svc.ReportTweet(ctx, 6, 102, spam, "")
	_ = svc.ReportUser(ctx, 6, 5, spam, "") // 針對 5 的案件
	for range 2 {
		if err := svc.DeleteUser(ctx, 5); err != nil {
			t.Fatal(err)
		}
	}
	cs := list(t, svc, open)
	if len(cs) != 1 || cs[0].TweetID != 102 || cs[0].ReportCount != 1 {
		t.Errorf("cases after delete = %+v", cs)
	}
}
