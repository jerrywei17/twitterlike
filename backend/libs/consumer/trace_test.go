package consumer

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/oteltest"
)

func TestHandleContinuesTrace(t *testing.T) {
	var got trace.SpanContext
	c := &Consumer{cfg: Config{
		Group: "fanout",
		Handlers: map[string]Handler{"twitterlike.events.v1.TweetCreated": func(ctx context.Context, _ Event) error {
			got = trace.SpanContextFromContext(ctx)
			return nil
		}},
	}}
	record := func() *kgo.Record {
		return &kgo.Record{Topic: "tweet.events.v1", Headers: []kgo.RecordHeader{
			{Key: "event-id", Value: []byte("7")}, {Key: "event-type", Value: []byte("twitterlike.events.v1.TweetCreated")},
		}}
	}

	t.Run("with trace header", func(t *testing.T) {
		pubCtx, pub := oteltest.Start(t, "publish TweetCreated")
		r := record()
		otel.GetTextMapPropagator().Inject(pubCtx, kafkax.HeaderCarrier{R: r})
		pub.End()

		if err := c.handle(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		traceID := pub.SpanContext().TraceID()
		if got.TraceID() != traceID {
			t.Fatalf("handler trace = %s, want %s", got.TraceID(), traceID)
		}
		span := oteltest.Find(t, traceID, "consume TweetCreated")
		if span.SpanKind() != trace.SpanKindConsumer || span.Parent().SpanID() != pub.SpanContext().SpanID() {
			t.Errorf("consume span kind = %v, parent = %s", span.SpanKind(), span.Parent().SpanID())
		}
		if got.SpanID() != span.SpanContext().SpanID() {
			t.Error("handler ctx should be inside the consume span")
		}
	})

	t.Run("without trace header", func(t *testing.T) {
		oteltest.Recorder(t)
		got = trace.SpanContext{}
		if err := c.handle(context.Background(), record()); err != nil {
			t.Fatal(err)
		}
		if got.IsValid() {
			t.Errorf("handler got a span %s for an event without trace", got.TraceID())
		}
	})
}
