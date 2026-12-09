package store

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jerrywei17/twitterlike/backend/libs/live"
)

// Subscriber 以一條 Redis pub/sub 連線訂閱本行程中所有串流需要的 channel，再分送給各串流。
// 第一個串流需要某個 channel 時才 SUBSCRIBE，最後一個離開時 UNSUBSCRIBE。
type Subscriber struct {
	ps  *redis.PubSub
	hub *live.Hub[string]
}

func NewSubscriber(ctx context.Context, rdb redis.UniversalClient) *Subscriber {
	s := &Subscriber{ps: rdb.Subscribe(ctx), hub: live.NewHub[string]()}
	s.hub.OnFirst = func(ch string) {
		if err := s.ps.Subscribe(context.WithoutCancel(ctx), ch); err != nil {
			slog.WarnContext(ctx, "redis subscribe failed", "channel", ch, "err", err)
		}
	}
	s.hub.OnLast = func(ch string) {
		if err := s.ps.Unsubscribe(context.WithoutCancel(ctx), ch); err != nil {
			slog.WarnContext(ctx, "redis unsubscribe failed", "channel", ch, "err", err)
		}
	}
	return s
}

// Subscribe 訂閱 channels 中任一個的訊號；回傳的 cancel 必須呼叫。
func (s *Subscriber) Subscribe(channels ...string) (<-chan struct{}, func()) {
	return s.hub.Subscribe(channels...)
}

// Run 分送收到的訊息直到 ctx 結束。go-redis 斷線時會自動重連並重新訂閱；
// 重連後通知所有串流重新計算（期間可能漏掉訊息）。
func (s *Subscriber) Run(ctx context.Context) error {
	// Receive 不會因 ctx 結束而返回：關閉連線讓它返回。
	stop := context.AfterFunc(ctx, func() { _ = s.ps.Close() })
	defer stop()
	backoff := 100 * time.Millisecond
	for {
		msg, err := s.ps.Receive(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.WarnContext(ctx, "redis pub/sub receive failed", "err", err, "backoff", backoff)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
			s.hub.NotifyAll()
			continue
		}
		backoff = 100 * time.Millisecond
		if m, ok := msg.(*redis.Message); ok {
			s.hub.Notify(m.Channel)
		}
	}
}
