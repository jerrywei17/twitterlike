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
//	    published_at TIMESTAMPTZ
//	);
//	CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;
//
// 投遞語意為 at-least-once：送進 Kafka 後、標記 published 前若失敗，事件會重送。
// 消費端須以 Kafka header HeaderEventID 去重。
package outbox

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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
	_, err = tx.Exec(ctx,
		`INSERT INTO outbox (id, topic, key, event_type, payload) VALUES ($1, $2, $3, $4, $5)`,
		m.ID, m.Topic, m.Key, string(proto.MessageName(m.Event)), payload)
	if err != nil {
		return fmt.Errorf("outbox: insert: %w", err)
	}
	return nil
}
