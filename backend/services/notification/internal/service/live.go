package service

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/twitterlike/backend/libs/live"
)

// UnreadChannel 是未讀數可能改變時的 Postgres NOTIFY channel（見 migrations/00003），payload 為使用者 ID。
const UnreadChannel = "notification_unread"

// Listener 以一條專用連線 LISTEN，把未讀數變動分送給本行程中的 Watch。
type Listener struct {
	pool *pgxpool.Pool
	hub  *live.Hub[int64]
}

func NewListener(pool *pgxpool.Pool) *Listener {
	return &Listener{pool: pool, hub: live.NewHub[int64]()}
}

// Run 持續監聽直到 ctx 結束；斷線時重連，並通知所有訂閱者重新計算（期間可能漏掉訊號）。
func (l *Listener) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		err := l.listen(ctx)
		if ctx.Err() != nil {
			return nil
		}
		slog.WarnContext(ctx, "notification listener disconnected; reconnecting", "err", err, "backoff", backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (l *Listener) listen(ctx context.Context) error {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// LISTEN 的狀態留在連線上：用完直接關閉，不放回連線池。
	defer func() { _ = conn.Hijack().Close(context.Background()) }()
	if _, err := conn.Exec(ctx, "LISTEN "+UnreadChannel); err != nil {
		return err
	}
	l.hub.NotifyAll()
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		if uid, err := strconv.ParseInt(n.Payload, 10, 64); err == nil {
			l.hub.Notify(uid)
		}
	}
}

// WatchUnread 先送出目前的未讀數，之後數量改變時再送；cfg.MaxDuration 到期或 ctx 結束時回傳 nil。
func (s *Service) WatchUnread(ctx context.Context, l *Listener, cfg live.WatchConfig, userID int64, send func(int64) error) error {
	sig, cancel := l.hub.Subscribe(userID)
	defer cancel()
	return live.Watch(ctx, cfg, sig, func(ctx context.Context) (int64, error) { return s.UnreadCount(ctx, userID) }, send)
}
