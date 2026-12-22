// Package outbox 實作 Transactional Outbox：
// 業務程式在自己的交易中呼叫 Enqueue 寫入事件，Relay 再把未送出的事件送進 Kafka。
//
// 使用的服務必須在自己的 migrations 建立下列資料表：
//
//	CREATE TABLE outbox (
//	    id           BIGINT      PRIMARY KEY,   -- 事件 ID
//	    topic        TEXT        NOT NULL,
//	    key          BYTEA       NOT NULL,
//	    event_type   TEXT        NOT NULL,      -- protobuf message 全名
//	    payload      BYTEA       NOT NULL,
//	    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
//	    published_at TIMESTAMPTZ,
//	    trace_context JSONB                     -- Enqueue 時的 W3C trace context（traceparent 等）
//	);
//	CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;
//
// Enqueue 會記下呼叫者 context 中的 trace，Relay 送出時以 producer span 接續並放進 Kafka header，
// libs/consumer 再從 header 接續，讓事件的處理與發出事件的請求在同一條 trace 上。
//
// 投遞語意為 at-least-once：送進 Kafka 後、標記 published 前若失敗，事件會重送。
// 消費端須以 Kafka header HeaderEventID 去重。
package outbox

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/protobuf/proto"
)

// Kafka record headers。
const (
	HeaderEventID   = "event-id"
	HeaderEventType = "event-type"
)

// Message 是一則待送出的事件。
type Message struct {
	ID    int64 // 事件 ID（Snowflake），同時是 outbox 主鍵與去重鍵
	Topic string
	Key   []byte // Kafka partition key；同 key 的事件保序
	Event proto.Message
}

// Enqueue 在呼叫者的交易中寫入事件。必須與業務資料寫在同一個 tx。
func Enqueue(ctx context.Context, tx pgx.Tx, m Message) error {
	payload, err := proto.Marshal(m.Event)
	if err != nil {
		return fmt.Errorf("outbox: marshal: %w", err)
	}
	var traceCtx any // 沒有 trace 時存成 NULL
	if carrier := (propagation.MapCarrier{}); injectTrace(ctx, carrier) {
		traceCtx = carrier
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO outbox (id, topic, key, event_type, payload, trace_context) VALUES ($1, $2, $3, $4, $5, $6)`,
		m.ID, m.Topic, m.Key, string(proto.MessageName(m.Event)), payload, traceCtx)
	if err != nil {
		return fmt.Errorf("outbox: insert: %w", err)
	}
	return nil
}

// injectTrace 把 ctx 中的 trace context 寫進 carrier，回傳是否有寫入。
func injectTrace(ctx context.Context, carrier propagation.MapCarrier) bool {
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return len(carrier) > 0
}
