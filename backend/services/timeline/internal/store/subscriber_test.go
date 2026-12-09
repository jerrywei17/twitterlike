package store

import (
	"context"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
)

func TestSubscriber(t *testing.T) {
	rdb := redistest.New(t)
	s := New(rdb)
	ctx, cancel := context.WithCancel(context.Background())
	sub := NewSubscriber(ctx, rdb)
	done := make(chan error, 1)
	go func() { done <- sub.Run(ctx) }()

	home, cancelHome := sub.Subscribe(HomeChannel(2))
	defer cancelHome()
	author, cancelAuthor := sub.Subscribe(UserChannel(1))
	defer cancelAuthor()

	expect := func(name string, ch <-chan struct{}, want bool) {
		t.Helper()
		select {
		case <-ch:
			if !want {
				t.Errorf("%s: unexpected signal", name)
			}
		case <-time.After(500 * time.Millisecond):
			if want {
				t.Errorf("%s: no signal", name)
			}
		}
	}
	// SUBSCRIBE 是非同步的：發布直到收到第一個訊號
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := s.AddTweet(ctx, 1, base); err != nil {
			t.Fatal(err)
		}
		select {
		case <-author:
		case <-time.After(100 * time.Millisecond):
			if time.Now().Before(deadline) {
				continue
			}
			t.Fatal("author channel never signalled")
		}
		break
	}
	expect("home before push", home, false)

	if err := s.PushToHomes(ctx, []int64{2, 3}, base+1); err != nil {
		t.Fatal(err)
	}
	expect("home after push", home, true)
	expect("author after push", author, false)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
