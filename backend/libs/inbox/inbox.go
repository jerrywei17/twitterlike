// Package inbox 讓事件消費端做到「恰好處理一次」的效果：
// 在處理事件的同一個交易中記錄 (consumer, event_id)，重複投遞的事件會被略過。
//
// 使用的服務必須在自己的 migrations 建立：
//
//	CREATE TABLE processed_events (
//	    consumer     TEXT        NOT NULL,
//	    event_id     BIGINT      NOT NULL,
//	    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
//	    PRIMARY KEY (consumer, event_id)
//	);
//	CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);
package inbox

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Process 若 (consumer, eventID) 尚未處理過，就在同一個交易中執行 fn 並記錄；
// fn 失敗則整個交易回滾（之後重試時會再執行）。回傳 fn 是否被執行。
func Process(ctx context.Context, pool *pgxpool.Pool, consumer string, eventID int64, fn func(pgx.Tx) error) (bool, error) {
	var ran bool
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO processed_events (consumer, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			consumer, eventID)
		if err != nil {
			return fmt.Errorf("inbox: record: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil // 已處理過
		}
		ran = true
		return fn(tx)
	})
	if err != nil {
		return false, err
	}
	return ran, nil
}

// Cleanup 刪除早於 olderThan 前處理的紀錄。保留期限必須長於事件可能被重送的時間（例如 Kafka 保留期）。
func Cleanup(ctx context.Context, pool *pgxpool.Pool, olderThan time.Duration) (int64, error) {
	tag, err := pool.Exec(ctx,
		`DELETE FROM processed_events WHERE processed_at < now() - make_interval(secs => $1)`,
		olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("inbox: cleanup: %w", err)
	}
	return tag.RowsAffected(), nil
}
