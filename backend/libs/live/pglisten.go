package live

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PGListener 以一條專用連線 LISTEN 一個 Postgres channel（payload 為使用者 ID），分送給本行程中訂閱該使用者的串流。
// 寫入端通常以 trigger 呼叫 pg_notify：NOTIFY 在交易提交時才送出，同一交易中相同 payload 只送一次。
type PGListener struct {
	pool    *pgxpool.Pool
	channel string
	hub     *Hub[int64]
}

// NewPGListener 的 channel 必須是合法的 SQL 識別字（由程式指定，不可來自外部輸入）。
func NewPGListener(pool *pgxpool.Pool, channel string) *PGListener {
	return &PGListener{pool: pool, channel: channel, hub: NewHub[int64]()}
}

// Subscribe 訂閱 userID 的訊號；回傳的 cancel 必須呼叫。
func (l *PGListener) Subscribe(userID int64) (<-chan struct{}, func()) {
	return l.hub.Subscribe(userID)
}

// Run 持續監聽直到 ctx 結束；斷線時重連，並通知所有訂閱者重新計算（期間可能漏掉訊號）。
func (l *PGListener) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		err := l.listen(ctx)
		if ctx.Err() != nil {
			return nil
		}
		slog.WarnContext(ctx, "pg listener disconnected; reconnecting", "channel", l.channel, "err", err, "backoff", backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (l *PGListener) listen(ctx context.Context) error {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// LISTEN 的狀態留在連線上：用完直接關閉，不放回連線池。
	defer func() { _ = conn.Hijack().Close(context.Background()) }()
	if _, err := conn.Exec(ctx, "LISTEN "+l.channel); err != nil {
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
