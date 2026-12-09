package service

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/notification/migrations"
)

func TestWatchUnread(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	svc := New(pool, nil, nil)
	l := NewListener(pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()

	counts := make(chan int64, 10)
	done := make(chan error, 1)
	go func() {
		done <- svc.WatchUnread(ctx, l, live.WatchConfig{}, 1, func(n int64) error { counts <- n; return nil })
	}()
	expect := func(want int64) {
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
	notify := func(id, actor int64) {
		t.Helper()
		if err := svc.Notify(ctx, Event{ID: id, Recipient: 1, Type: notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW, Actor: actor, Time: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	waitListening(t, pool)
	notify(100, 2)
	expect(1)
	notify(101, 3)
	expect(2)
	if err := svc.Mute(ctx, 1, 3); err != nil { // 靜音的人造成的通知不計
		t.Fatal(err)
	}
	expect(1)
	if err := svc.SetSuspended(ctx, 2, true); err != nil { // 停權的人造成的通知不計
		t.Fatal(err)
	}
	expect(0)
	if err := svc.SetSuspended(ctx, 2, false); err != nil {
		t.Fatal(err)
	}
	expect(1)
	if err := svc.MarkRead(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	expect(0)

	// 別人的通知不會觸發
	if err := svc.Notify(ctx, Event{ID: 102, Recipient: 9, Type: notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW, Actor: 2, Time: time.Now()}); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-counts:
		t.Fatalf("unexpected update %d", n)
	case <-time.After(300 * time.Millisecond):
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch returned %v", err)
	}
}

// waitListening 等待 Listener 的 LISTEN 生效（Run 是非同步啟動的）。
func waitListening(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	for range 50 {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND query = 'LISTEN `+UnreadChannel+`'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("listener did not start")
}
