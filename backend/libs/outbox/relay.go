package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
)

var tracer = otel.Tracer("github.com/jerrywei17/twitterlike/backend/libs/outbox")

// Producer 是 Relay 需要的 Kafka 能力（*kgo.Client 即滿足）。
type Producer interface {
	ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
}

// relayLockKey 是 Postgres advisory lock 的鍵。每個服務有自己的 database，
// 同一 database 內同時只有一個 Relay 在送，確保事件依 ID 順序送出。
const relayLockKey = 0x6f7574626f78 // "outbox"

// Relay 輪詢 outbox，把未送出的事件送進 Kafka。可在多個副本同時執行，只有一個會實際運作。
type Relay struct {
	pool     *pgxpool.Pool
	producer Producer

	BatchSize    int           // 每次最多送出幾則，預設 100
	PollInterval time.Duration // 沒有事件時的輪詢間隔，預設 200ms
	Retention    time.Duration // 已送出事件保留多久再刪除，預設 24h
}

func NewRelay(pool *pgxpool.Pool, producer Producer) *Relay {
	return &Relay{
		pool:         pool,
		producer:     producer,
		BatchSize:    100,
		PollInterval: 200 * time.Millisecond,
		Retention:    24 * time.Hour,
	}
}

// Run 持續送出事件直到 ctx 被取消。錯誤會記錄並以指數退避重試，不會讓 Run 結束。
func (r *Relay) Run(ctx context.Context) error {
	const maxBackoff = 30 * time.Second
	backoff := time.Second
	lastCleanup := time.Time{}

	for {
		n, err := r.RunOnce(ctx)
		if ctx.Err() != nil {
			return nil
		}
		var wait time.Duration
		switch {
		case err != nil:
			slog.ErrorContext(ctx, "outbox relay failed", "err", err, "retry_in", backoff)
			wait = backoff
			backoff = min(backoff*2, maxBackoff)
		case n == r.BatchSize:
			backoff = time.Second
			continue // 還有積壓，立刻再送
		default:
			backoff = time.Second
			wait = r.PollInterval
		}

		if time.Since(lastCleanup) > time.Minute {
			if err := r.cleanup(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "outbox cleanup failed", "err", err)
			}
			lastCleanup = time.Now()
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

// RunOnce 送出一批事件，回傳送出數量。其他副本持有鎖時回傳 0。
func (r *Relay) RunOnce(ctx context.Context) (int, error) {
	var sent int
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, relayLockKey).Scan(&locked); err != nil {
			return fmt.Errorf("advisory lock: %w", err)
		}
		if !locked {
			return nil
		}

		rows, err := tx.Query(ctx, `
			SELECT id, topic, key, event_type, payload, created_at, trace_context
			FROM outbox
			WHERE published_at IS NULL
			ORDER BY id
			LIMIT $1`, r.BatchSize)
		if err != nil {
			return fmt.Errorf("select: %w", err)
		}
		var (
			ids     []int64
			records []*kgo.Record
			spans   []trace.Span // 與 records 對應；沒有 trace 的事件為 nil
		)
		for rows.Next() {
			var (
				id        int64
				topic     string
				key, val  []byte
				eventType string
				createdAt time.Time
				traceCtx  map[string]string
			)
			if err := rows.Scan(&id, &topic, &key, &eventType, &val, &createdAt, &traceCtx); err != nil {
				rows.Close()
				return fmt.Errorf("scan: %w", err)
			}
			rec := &kgo.Record{
				Topic: topic,
				Key:   key,
				Value: val,
				Headers: []kgo.RecordHeader{
					{Key: HeaderEventID, Value: []byte(strconv.FormatInt(id, 10))},
					{Key: HeaderEventType, Value: []byte(eventType)},
				},
			}
			ids = append(ids, id)
			records = append(records, rec)
			spans = append(spans, startPublishSpan(ctx, rec, id, eventType, createdAt, traceCtx))
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("rows: %w", err)
		}
		if len(records) == 0 {
			return nil
		}

		results := r.producer.ProduceSync(ctx, records...)
		endPublishSpans(records, spans, results)
		if err := results.FirstErr(); err != nil {
			return fmt.Errorf("produce: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = ANY($1)`, ids); err != nil {
			return fmt.Errorf("mark published: %w", err)
		}
		sent = len(ids)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("outbox relay: %w", err)
	}
	return sent, nil
}

func (r *Relay) cleanup(ctx context.Context) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM outbox WHERE published_at < now() - make_interval(secs => $1)`,
		r.Retention.Seconds())
	return err
}

// startPublishSpan 為有 trace context 的事件開始 producer span，並把它寫進 record 的 header。
// span 從事件寫入 outbox 的時間開始，長度即事件在 outbox 中等待加上送進 Kafka 的時間。
func startPublishSpan(ctx context.Context, rec *kgo.Record, id int64, eventType string, createdAt time.Time, traceCtx map[string]string) trace.Span {
	if len(traceCtx) == 0 {
		return nil
	}
	prop := otel.GetTextMapPropagator()
	parent := prop.Extract(ctx, propagation.MapCarrier(traceCtx))
	if !trace.SpanContextFromContext(parent).IsValid() {
		return nil
	}
	sctx, span := tracer.Start(parent, "publish "+shortName(eventType),
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithTimestamp(createdAt),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.operation.type", "publish"),
			attribute.String("messaging.destination.name", rec.Topic),
			attribute.String("messaging.message.id", strconv.FormatInt(id, 10)),
			attribute.String("twitterlike.event.type", eventType),
		))
	prop.Inject(sctx, kafkax.HeaderCarrier{R: rec})
	return span
}

// endPublishSpans 結束 span。ProduceSync 的結果依完成順序排列，因此以 record 對應。
func endPublishSpans(records []*kgo.Record, spans []trace.Span, results kgo.ProduceResults) {
	errs := make(map[*kgo.Record]error, len(results))
	for _, res := range results {
		errs[res.Record] = res.Err
	}
	for i, span := range spans {
		if span == nil {
			continue
		}
		if err := errs[records[i]]; err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "produce failed")
		}
		span.End()
	}
}

// shortName 取 protobuf 全名的最後一段，例如 twitterlike.events.v1.TweetCreated → TweetCreated。
func shortName(fullName string) string {
	return fullName[strings.LastIndexByte(fullName, '.')+1:]
}
