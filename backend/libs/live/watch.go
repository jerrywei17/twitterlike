package live

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"
)

// WatchConfig 是串流的節奏。
type WatchConfig struct {
	// 串流最長持續時間；到期時正常結束，客戶端重新連線（取得新的 access token、重新訂閱）。
	// 實際長度會隨機縮短最多 10%，避免大量客戶端同時重連。0 表示不限。
	MaxDuration time.Duration
	// 兩次重新計算的最短間隔：訊號密集時合併。
	MinInterval time.Duration
}

// Watch 先計算並送出一次，之後每次收到訊號時重新計算，只在值改變時送出。
// ctx 結束（客戶端離開）或到達 MaxDuration 時回傳 nil；第一次 compute 失敗、或 send 失敗時回傳該錯誤。
// 之後的 compute 失敗（例如上游暫時故障）只記錄，保留上次的值，下一個訊號再試。
func Watch[T comparable](ctx context.Context, cfg WatchConfig, signals <-chan struct{}, compute func(context.Context) (T, error), send func(T) error) error {
	var deadline <-chan time.Time
	if cfg.MaxDuration > 0 {
		d := cfg.MaxDuration - time.Duration(rand.Int64N(int64(cfg.MaxDuration)/10+1))
		t := time.NewTimer(d)
		defer t.Stop()
		deadline = t.C
	}
	last, err := compute(ctx)
	if err != nil {
		return err
	}
	if err := send(last); err != nil {
		return err
	}
	lastAt := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-deadline:
			return nil
		case <-signals:
		}
		if wait := cfg.MinInterval - time.Since(lastAt); wait > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-deadline:
				return nil
			case <-time.After(wait):
			}
		}
		v, err := compute(ctx)
		lastAt = time.Now()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.WarnContext(ctx, "live: recompute failed; keeping last value", "err", err)
			continue
		}
		if v == last {
			continue
		}
		last = v
		if err := send(v); err != nil {
			return err
		}
	}
}
