package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

func TestPoll(t *testing.T) {
	svc, ctx := newSvc(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	// 驗證
	for name, p := range map[string]*PollInput{
		"one option":   {Options: []string{"a"}, DurationMinutes: 60},
		"five options": {Options: []string{"a", "b", "c", "d", "e"}, DurationMinutes: 60},
		"blank option": {Options: []string{"a", "  "}, DurationMinutes: 60},
		"long option":  {Options: []string{"a", strings.Repeat("字", MaxPollOptionLen+1)}, DurationMinutes: 60},
		"newline":      {Options: []string{"a", "b\nc"}, DurationMinutes: 60},
		"too short":    {Options: []string{"a", "b"}, DurationMinutes: 4},
		"too long":     {Options: []string{"a", "b"}, DurationMinutes: 7*24*60 + 1},
	} {
		if _, err := svc.Post(ctx, 1, Draft{Text: "q", Poll: p}); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	v, err := svc.Post(ctx, 1, Draft{Text: "午餐吃什麼？", Poll: &PollInput{Options: []string{" 麵 ", "飯", "都不要"}, DurationMinutes: 60}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Poll == nil || len(v.Poll.Options) != 3 || v.Poll.Options[0].Label != "麵" || !v.Poll.EndsAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("created poll = %+v", v.Poll)
	}

	// 還沒投票：看不到各選項票數；作者看得到
	if got, _ := svc.Get(ctx, 2, v.ID); got.Poll == nil || !got.Poll.ResultsHidden {
		t.Errorf("viewer 2 before voting = %+v", got.Poll)
	}
	if got, _ := svc.Get(ctx, 1, v.ID); got.Poll.ResultsHidden {
		t.Error("author sees hidden results")
	}

	// 投票
	if _, err := svc.Vote(ctx, 1, v.ID, 1); !errors.Is(err, ErrPermissionDenied) {
		t.Errorf("author votes: err = %v", err)
	}
	if _, err := svc.Vote(ctx, 2, v.ID, 4); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("bad option: err = %v", err)
	}
	p, err := svc.Vote(ctx, 2, v.ID, 2)
	if err != nil || p.Voted != 2 || p.ResultsHidden || p.Options[1].Votes != 1 || p.Total() != 1 {
		t.Fatalf("vote = %+v, %v", p, err)
	}
	if _, err := svc.Vote(ctx, 2, v.ID, 1); !errors.Is(err, ErrAlreadyVoted) {
		t.Errorf("vote twice: err = %v", err)
	}
	// 透過轉推投票：算在原文
	rt, _ := svc.Retweet(ctx, 4, v.ID)
	if p, err := svc.Vote(ctx, 3, rt.ID, 2); err != nil || p.Options[1].Votes != 2 {
		t.Errorf("vote via retweet = %+v, %v", p, err)
	}
	if got, _ := svc.BatchGet(ctx, 3, []int64{rt.ID}); len(got) != 1 || got[0].Original.Poll == nil || got[0].Original.Poll.Voted != 2 {
		t.Errorf("retweet shows original poll = %+v", got)
	}
	// 沒有投票的貼文
	plain, _ := svc.Create(ctx, 1, "plain", 0, nil)
	if _, err := svc.Vote(ctx, 2, plain.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("no poll: err = %v", err)
	}

	// 結束後：所有人都看得到結果，不能再投
	now = now.Add(time.Hour)
	if got, _ := svc.Get(ctx, 5, v.ID); got.Poll.ResultsHidden || got.Poll.Options[1].Votes != 2 || !got.Poll.Closed(now) {
		t.Errorf("closed poll = %+v", got.Poll)
	}
	if _, err := svc.Vote(ctx, 5, v.ID, 1); !errors.Is(err, ErrPollClosed) {
		t.Errorf("vote after close: err = %v", err)
	}

	// 帳號刪除：投票紀錄移除、票數保留
	if _, err := svc.DeleteAllByAuthor(ctx, 2); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM poll_votes WHERE user_id = 2`).Scan(&n)
	if got, _ := svc.Get(ctx, 1, v.ID); n != 0 || got.Poll.Options[1].Votes != 2 {
		t.Errorf("after purge: votes rows = %d, count = %d", n, got.Poll.Options[1].Votes)
	}
}

func TestPollWithMediaRejected(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	media.add(1, 1)
	_, err := svc.Post(ctx, 1, Draft{Text: "q", Media: []MediaInput{{MediaID: 1}}, Poll: &PollInput{Options: []string{"a", "b"}, DurationMinutes: 60}})
	if !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("err = %v", err)
	}
}
