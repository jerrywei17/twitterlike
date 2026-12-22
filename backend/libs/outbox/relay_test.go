package outbox

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/oteltest"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
)

var schema = fstest.MapFS{"00001_outbox.sql": {Data: []byte(`
-- +goose Up
CREATE TABLE outbox (
    id           BIGINT      PRIMARY KEY,
    topic        TEXT        NOT NULL,
    key          BYTEA       NOT NULL,
    event_type   TEXT        NOT NULL,
    payload      BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ,
    trace_context JSONB
);
`)}}

type fakeProducer struct {
	mu      sync.Mutex
	err     error
	records []*kgo.Record
}

func (f *fakeProducer) ProduceSync(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(kgo.ProduceResults, len(rs))
	for i, r := range rs {
		out[i] = kgo.ProduceResult{Record: r, Err: f.err}
		if f.err == nil {
			f.records = append(f.records, r)
		}
	}
	return out
}

func enqueue(t *testing.T, pool *pgxpool.Pool, ids ...int64) {
	t.Helper()
	enqueueCtx(t, context.Background(), pool, ids...)
}

func enqueueCtx(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ids ...int64) {
	t.Helper()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, id := range ids {
			if err := Enqueue(ctx, tx, Message{
				ID:    id,
				Topic: "test.events",
				Key:   []byte("k"),
				Event: wrapperspb.Int64(id),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func unpublished(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRelay(t *testing.T) {
	pool := pgtest.New(t, schema)
	ctx := context.Background()

	reset := func(t *testing.T) {
		t.Helper()
		if _, err := pool.Exec(ctx, `TRUNCATE outbox`); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("sends in id order with headers and marks published", func(t *testing.T) {
		reset(t)
		enqueue(t, pool, 3, 1, 2)
		p := &fakeProducer{}
		r := NewRelay(pool, p)
		r.BatchSize = 2

		n1, err := r.RunOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n2, err := r.RunOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n1 != 2 || n2 != 1 {
			t.Fatalf("sent %d then %d, want 2 then 1", n1, n2)
		}
		for i, rec := range p.records {
			want := int64(i + 1)
			if got := header(rec, HeaderEventID); got != strconv.FormatInt(want, 10) {
				t.Errorf("record %d event-id = %q, want %d", i, got, want)
			}
			if got := header(rec, HeaderEventType); got != "google.protobuf.Int64Value" {
				t.Errorf("event-type = %q", got)
			}
			var v wrapperspb.Int64Value
			if err := proto.Unmarshal(rec.Value, &v); err != nil || v.Value != want {
				t.Errorf("payload = %v, %v", &v, err)
			}
		}
		if n := unpublished(t, pool); n != 0 {
			t.Errorf("unpublished = %d, want 0", n)
		}
	})

	t.Run("carries the request trace through kafka headers", func(t *testing.T) {
		reset(t)
		reqCtx, req := oteltest.Start(t, "request")
		enqueueCtx(t, reqCtx, pool, 40)
		req.End()
		enqueue(t, pool, 41) // 沒有 trace 的事件（例如背景工作）

		p := &fakeProducer{}
		if _, err := NewRelay(pool, p).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if len(p.records) != 2 {
			t.Fatalf("records = %d", len(p.records))
		}

		traced := otel.GetTextMapPropagator().Extract(ctx, kafkax.HeaderCarrier{R: p.records[0]})
		sc := trace.SpanContextFromContext(traced)
		traceID := req.SpanContext().TraceID()
		if sc.TraceID() != traceID {
			t.Fatalf("kafka header trace = %s, want %s", sc.TraceID(), traceID)
		}
		pub := oteltest.Find(t, traceID, "publish Int64Value")
		if pub.SpanKind() != trace.SpanKindProducer || pub.Parent().SpanID() != req.SpanContext().SpanID() {
			t.Errorf("publish span kind = %v, parent = %s; want producer under the request", pub.SpanKind(), pub.Parent().SpanID())
		}
		if sc.SpanID() != pub.SpanContext().SpanID() {
			t.Error("consumers should continue from the publish span")
		}

		if got := header(p.records[1], "traceparent"); got != "" {
			t.Errorf("event without trace got traceparent %q", got)
		}
	})

	t.Run("produce failure leaves events unpublished", func(t *testing.T) {
		reset(t)
		enqueue(t, pool, 10, 11)
		r := NewRelay(pool, &fakeProducer{err: errors.New("broker down")})
		if _, err := r.RunOnce(ctx); err == nil {
			t.Fatal("expected error")
		}
		if n := unpublished(t, pool); n != 2 {
			t.Errorf("unpublished = %d, want 2", n)
		}
	})

	t.Run("only one relay runs at a time", func(t *testing.T) {
		reset(t)
		enqueue(t, pool, 20)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, relayLockKey); err != nil {
			t.Fatal(err)
		}
		n, err := NewRelay(pool, &fakeProducer{}).RunOnce(ctx)
		if err != nil || n != 0 {
			t.Fatalf("RunOnce = %d, %v; want 0, nil while lock is held", n, err)
		}
	})

	t.Run("cleanup deletes old published events only", func(t *testing.T) {
		reset(t)
		enqueue(t, pool, 30, 31, 32)
		_, err := pool.Exec(ctx, `UPDATE outbox SET published_at = now() - interval '2 hours' WHERE id = 30;
			UPDATE outbox SET published_at = now() WHERE id = 31`)
		if err != nil {
			t.Fatal(err)
		}
		r := NewRelay(pool, &fakeProducer{})
		r.Retention = time.Hour
		if err := r.cleanup(ctx); err != nil {
			t.Fatal(err)
		}
		var ids []int64
		rows, _ := pool.Query(ctx, `SELECT id FROM outbox ORDER BY id`)
		ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 2 || ids[0] != 31 || ids[1] != 32 {
			t.Errorf("remaining = %v, want [31 32]", ids)
		}
	})
}

func header(r *kgo.Record, key string) string {
	for _, h := range r.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}
