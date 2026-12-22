// Package consumer 以 Kafka consumer group 消費 libs/outbox 送出的事件，依 event-type header 分派給處理函式。
//
// 投遞語意為 at-least-once：處理完一批才提交 offset，當機或重新分派時事件可能重送，
// 處理函式應以 libs/inbox 去重。處理失敗會以指數退避重試（會暫停該批後續事件，保持同 key 的順序）；
// 以 Permanent 包裝的錯誤或無法解析的事件則記錄後略過。
//
// 事件帶有 trace context（由 libs/outbox 的 relay 放進 header）時，處理過程是該 trace 上的一個 consumer span，
// 處理函式收到的 ctx 也在這個 span 底下。
package consumer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
)

// Event 是一則收到的事件。
type Event struct {
	ID        int64
	Type      string // protobuf message 全名
	Key       []byte
	Payload   []byte
	Topic     string
	Partition int32
	Offset    int64
}

// Handler 處理一種事件類型。
type Handler func(ctx context.Context, e Event) error

var errPermanent = errors.New("permanent")

var tracer = otel.Tracer("github.com/jerrywei17/twitterlike/backend/libs/consumer")

// Permanent 標示重試也不會成功的錯誤（例如 payload 無法解碼）；事件會被記錄後略過。
func Permanent(err error) error { return fmt.Errorf("%w: %w", errPermanent, err) }

type Config struct {
	Group    string
	Topics   []string
	Handlers map[string]Handler // event type → handler；未列出的類型略過
	// 重試退避，預設 200ms 起、最多 30s。
	MinBackoff, MaxBackoff time.Duration
}

type Consumer struct {
	cl  *kgo.Client
	cfg Config
}

func New(ctx context.Context, kcfg kafkax.Config, clientID string, cfg Config) (*Consumer, error) {
	if cfg.Group == "" || len(cfg.Topics) == 0 {
		return nil, errors.New("consumer: group and topics are required")
	}
	if cfg.MinBackoff == 0 {
		cfg.MinBackoff = 200 * time.Millisecond
	}
	if cfg.MaxBackoff == 0 {
		cfg.MaxBackoff = 30 * time.Second
	}
	cl, err := kafkax.NewClient(ctx, kcfg, clientID,
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(cfg.Topics...),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(), // 處理並提交完一批後才允許重新分派，避免重複處理
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		return nil, err
	}
	return &Consumer{cl: cl, cfg: cfg}, nil
}

// Close 離開 consumer group（最多等 10 秒）並關閉連線。須在 Run 返回後呼叫。
func (c *Consumer) Close() {
	c.cl.AllowRebalance()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.cl.LeaveGroupContext(ctx); err != nil {
		slog.Warn("kafka leave group", "err", err)
	}
	c.cl.Close()
}

// Run 持續消費直到 ctx 取消。
func (c *Consumer) Run(ctx context.Context) error {
	// BlockRebalanceOnPoll：每次 PollFetches 之後都必須 AllowRebalance，
	// 否則離開 group（Close）會一直等待而卡住。
	defer c.cl.AllowRebalance()
	for {
		fetches := c.cl.PollFetches(ctx)
		if ctx.Err() != nil {
			return nil
		}
		fetches.EachError(func(topic string, p int32, err error) {
			slog.WarnContext(ctx, "kafka fetch error", "topic", topic, "partition", p, "err", err)
		})
		var stopped bool
		fetches.EachRecord(func(r *kgo.Record) {
			if stopped {
				return
			}
			if err := c.handle(ctx, r); err != nil {
				stopped = true // ctx 已取消
			}
		})
		if stopped {
			return nil
		}
		if err := c.cl.CommitUncommittedOffsets(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "kafka commit failed", "err", err)
		}
		c.cl.AllowRebalance()
	}
}

// handle 處理一則紀錄，暫時性錯誤會一直重試；只有 ctx 取消時回傳錯誤。
func (c *Consumer) handle(ctx context.Context, r *kgo.Record) error {
	e, err := parse(r)
	if err != nil {
		slog.ErrorContext(ctx, "skipping malformed event", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "err", err)
		return nil
	}
	h, ok := c.cfg.Handlers[e.Type]
	if !ok {
		return nil // 不關心的事件類型
	}
	hctx, span := c.startSpan(ctx, r, e)
	if span != nil {
		defer span.End()
	}
	err = retry(hctx, c.cfg.MinBackoff, c.cfg.MaxBackoff, func() error { return h(hctx, e) }, func(err error, attempt int, wait time.Duration) {
		slog.ErrorContext(hctx, "event handler failed; retrying",
			"type", e.Type, "event_id", e.ID, "attempt", attempt, "retry_in", wait, "err", err)
		if span != nil {
			span.RecordError(err, trace.WithAttributes(attribute.Int("attempt", attempt)))
		}
	}, func(err error) {
		slog.ErrorContext(hctx, "skipping event after permanent error", "type", e.Type, "event_id", e.ID, "err", err)
		if span != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "skipped after permanent error")
		}
	})
	if err != nil && span != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

// startSpan 在事件帶有 trace context 時開始 consumer span；沒有時回傳原 ctx 與 nil。
func (c *Consumer) startSpan(ctx context.Context, r *kgo.Record, e Event) (context.Context, trace.Span) {
	parent := otel.GetTextMapPropagator().Extract(ctx, kafkax.HeaderCarrier{R: r})
	if !trace.SpanContextFromContext(parent).IsValid() {
		return ctx, nil
	}
	name := e.Type[strings.LastIndexByte(e.Type, '.')+1:]
	return tracer.Start(parent, "consume "+name,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.operation.type", "process"),
			attribute.String("messaging.destination.name", r.Topic),
			attribute.String("messaging.consumer.group.name", c.cfg.Group),
			attribute.Int("messaging.destination.partition.id", int(r.Partition)),
			attribute.Int64("messaging.kafka.offset", r.Offset),
			attribute.String("messaging.message.id", strconv.FormatInt(e.ID, 10)),
			attribute.String("twitterlike.event.type", e.Type),
		))
}

func retry(ctx context.Context, minB, maxB time.Duration, fn func() error, onRetry func(error, int, time.Duration), onSkip func(error)) error {
	wait := minB
	for attempt := 1; ; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		if errors.Is(err, errPermanent) {
			onSkip(err)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		onRetry(err, attempt, wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, maxB)
	}
}

func parse(r *kgo.Record) (Event, error) {
	e := Event{Key: r.Key, Payload: r.Value, Topic: r.Topic, Partition: r.Partition, Offset: r.Offset}
	for _, h := range r.Headers {
		switch h.Key {
		case outbox.HeaderEventID:
			id, err := strconv.ParseInt(string(h.Value), 10, 64)
			if err != nil {
				return Event{}, fmt.Errorf("bad %s header: %w", outbox.HeaderEventID, err)
			}
			e.ID = id
		case outbox.HeaderEventType:
			e.Type = string(h.Value)
		}
	}
	if e.ID == 0 || e.Type == "" {
		return Event{}, errors.New("missing event-id or event-type header")
	}
	return e, nil
}
