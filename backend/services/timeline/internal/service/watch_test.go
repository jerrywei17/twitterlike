package service

import (
	"context"
	"errors"
	"testing"
	"time"

	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

func TestWatchHome(t *testing.T) {
	rdb := redistest.New(t)
	st := store.New(rdb)
	f := &fakes{
		following: map[int64][]int64{1: {2, 4, 9}},
		popular:   map[int64][]int64{1: {9}},
		tweets:    map[int64]*tweetv1.Tweet{},
		profiles:  map[int64]*userv1.Profile{1: {UserId: 1}, 2: {UserId: 2}, 4: {UserId: 4}, 9: {UserId: 9}},
		muted:     map[int64][]int64{1: {4}},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := store.NewSubscriber(ctx, rdb)
	go func() { _ = sub.Run(ctx) }()

	// 先建好所有貼文（fake 不是並行安全的）；推送到 Redis 前它們不會出現在首頁
	for id, author := range map[int64]int64{101: 2, 102: 2, 103: 9, 104: 4, 105: 1, 106: 2} {
		f.tweets[id] = &tweetv1.Tweet{Id: id, AuthorId: author}
	}
	_ = st.PushToHomes(ctx, []int64{1}, 101)

	counts := make(chan int32, 10)
	go func() {
		_ = svc.WatchHome(ctx, sub, live.WatchConfig{}, 1, 101, func(n int32) error { counts <- n; return nil })
	}()
	expect := func(want int32) {
		t.Helper()
		select {
		case n := <-counts:
			if n != want {
				t.Fatalf("count = %d, want %d", n, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no update; want %d", want)
		}
	}
	expect(0)

	// SUBSCRIBE 是非同步的：重複推送直到收到第一次更新（ZADD 冪等）
	deadline := time.Now().Add(5 * time.Second)
	for got := false; !got; {
		_ = st.PushToHomes(ctx, []int64{1}, 102)
		select {
		case n := <-counts:
			if n != 1 {
				t.Fatalf("count = %d, want 1", n)
			}
			got = true
		case <-time.After(100 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("no update after push")
			}
		}
	}

	// 大帳號：不推送，從作者 channel 得知
	_ = st.AddTweet(ctx, 9, 103)
	expect(2)

	// 靜音的作者：數量不變，不送
	_ = st.PushToHomes(ctx, []int64{1}, 104)
	// 自己的貼文：不計
	_ = st.AddTweet(ctx, 1, 105)
	_ = st.PushToHomes(ctx, []int64{1}, 105)
	select {
	case n := <-counts:
		t.Fatalf("unexpected update %d", n)
	case <-time.After(500 * time.Millisecond):
	}

	_ = st.PushToHomes(ctx, []int64{1}, 106)
	expect(3)
}

func TestWatchList(t *testing.T) {
	rdb := redistest.New(t)
	st := store.New(rdb)
	f := &fakes{
		tweets:   map[int64]*tweetv1.Tweet{},
		profiles: map[int64]*userv1.Profile{1: {UserId: 1}, 2: {UserId: 2}, 3: {UserId: 3}, 4: {UserId: 4}},
		muted:    map[int64][]int64{1: {3}},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10).WithLists(fakeLists{50: {1, 2, 3}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := store.NewSubscriber(ctx, rdb)
	go func() { _ = sub.Run(ctx) }()

	// 看不到的列表
	if err := svc.WatchList(ctx, sub, live.WatchConfig{}, 1, 404, 0, func(int32) error { return nil }); !errors.Is(err, ErrListNotFound) {
		t.Fatalf("unknown list: err = %v", err)
	}

	for id, author := range map[int64]int64{101: 2, 102: 2, 103: 4, 104: 3, 105: 1, 106: 2} {
		f.tweets[id] = &tweetv1.Tweet{Id: id, AuthorId: author}
	}
	_ = st.AddTweet(ctx, 2, 101)

	counts := make(chan int32, 10)
	go func() {
		_ = svc.WatchList(ctx, sub, live.WatchConfig{}, 1, 50, 101, func(n int32) error { counts <- n; return nil })
	}()
	expect := func(want int32) {
		t.Helper()
		select {
		case n := <-counts:
			if n != want {
				t.Fatalf("count = %d, want %d", n, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no update; want %d", want)
		}
	}
	expect(0)

	// SUBSCRIBE 是非同步的：重複發文直到收到第一次更新（ZADD 冪等）
	deadline := time.Now().Add(5 * time.Second)
	for got := false; !got; {
		_ = st.AddTweet(ctx, 2, 102)
		select {
		case n := <-counts:
			if n != 1 {
				t.Fatalf("count = %d, want 1", n)
			}
			got = true
		case <-time.After(100 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("no update after tweet")
			}
		}
	}

	// 不是成員、被讀者靜音的成員、讀者自己：數量不變，不送
	_ = st.AddTweet(ctx, 4, 103)
	_ = st.AddTweet(ctx, 3, 104)
	_ = st.AddTweet(ctx, 1, 105)
	select {
	case n := <-counts:
		t.Fatalf("unexpected update %d", n)
	case <-time.After(500 * time.Millisecond):
	}

	_ = st.AddTweet(ctx, 2, 106)
	expect(2)
}
