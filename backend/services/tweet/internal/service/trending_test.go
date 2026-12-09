package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
)

func TestTrending(t *testing.T) {
	svc, ctx := newSvc(t)
	now := time.Now()
	svc.now = func() time.Time { return now }
	post := func(author int64, text string) {
		t.Helper()
		if _, err := svc.Create(ctx, author, text, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	// #go：3 人；#spam：1 人發 5 則；#台灣：2 人；最近一則寫成 #GoLang
	post(1, "#go 第一")
	post(2, "#Go #台灣")
	post(3, "學 #GO")
	for range 5 {
		post(4, "#spam")
	}
	post(5, "#台灣 #golang")
	post(6, "#GoLang")
	if _, err := svc.Retweet(ctx, 7, mustLatest(t, svc)); err != nil { // 轉推不算
		t.Fatal(err)
	}
	// 超過 24 小時的貼文不算
	old := idgen.MinID(now.Add(-25 * time.Hour))
	if _, err := svc.pool.Exec(ctx, `INSERT INTO tweets (id, author_id, text, created_at, conversation_id, hashtags)
		SELECT $1::BIGINT + g, 100 + g, '#old', now(), $1::BIGINT + g, '{old}' FROM generate_series(1, 9) g`, old); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Trending(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []Trend{
		{Tag: "GO", TweetCount: 3, UserCount: 3}, // 寫法取最近一則
		{Tag: "GoLang", TweetCount: 2, UserCount: 2},
		{Tag: "台灣", TweetCount: 2, UserCount: 2},
		{Tag: "spam", TweetCount: 5, UserCount: 1},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Trending = %+v\nwant %+v", got, want)
	}
	if got, _ := svc.Trending(ctx, 2); len(got) != 2 {
		t.Errorf("limit 2 returned %d", len(got))
	}

	// 快取：TTL 內不重新統計，過期後才反映新貼文
	post(8, "#新標籤")
	post(9, "#新標籤")
	post(10, "#新標籤")
	post(11, "#新標籤")
	if got, _ := svc.Trending(ctx, 1); got[0].Tag != "GO" {
		t.Errorf("cached top = %+v", got[0])
	}
	now = now.Add(TrendingTTL)
	if got, _ := svc.Trending(ctx, 1); got[0].Tag != "新標籤" || got[0].UserCount != 4 {
		t.Errorf("refreshed top = %+v", got[0])
	}

	for _, bad := range []int32{-1, MaxTrendingLimit + 1} {
		if _, err := svc.Trending(ctx, bad); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("Trending(%d) err = %v", bad, err)
		}
	}
}

func mustLatest(t *testing.T, svc *Service) int64 {
	t.Helper()
	var id int64
	if err := svc.pool.QueryRow(t.Context(), `SELECT max(id) FROM tweets`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
