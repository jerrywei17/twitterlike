package observability

import (
	"bytes"
	"context"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestSampler(t *testing.T) {
	tr := sdktrace.NewTracerProvider(sdktrace.WithSampler(Sampler())).Tracer("test")
	ctx := context.Background()

	for kind, want := range map[trace.SpanKind]bool{
		trace.SpanKindServer:   true,
		trace.SpanKindConsumer: true,
		trace.SpanKindInternal: true,
		trace.SpanKindClient:   false, // 背景工作的 DB／Redis／RPC 呼叫不開始新的 trace
		trace.SpanKindProducer: false,
	} {
		_, s := tr.Start(ctx, "root", trace.WithSpanKind(kind))
		if got := s.SpanContext().IsSampled(); got != want {
			t.Errorf("root %v sampled = %v, want %v", kind, got, want)
		}
		s.End()
	}

	reqCtx, req := tr.Start(ctx, "request", trace.WithSpanKind(trace.SpanKindServer))
	defer req.End()
	_, db := tr.Start(reqCtx, "SELECT", trace.WithSpanKind(trace.SpanKindClient))
	defer db.End()
	if !db.SpanContext().IsSampled() || db.SpanContext().TraceID() != req.SpanContext().TraceID() {
		t.Error("client span under a sampled request should be sampled in the same trace")
	}
}

func TestLoggerAddsTraceIDs(t *testing.T) {
	var buf bytes.Buffer
	logger := newLogger(&buf, "svc", "info", "json")
	tr := sdktrace.NewTracerProvider().Tracer("test")
	ctx, span := tr.Start(context.Background(), "op")
	defer span.End()

	logger.InfoContext(ctx, "with trace")
	logger.Info("without trace")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines", len(lines))
	}
	if want := `"trace_id":"` + span.SpanContext().TraceID().String() + `"`; !strings.Contains(lines[0], want) {
		t.Errorf("line %q lacks %s", lines[0], want)
	}
	if strings.Contains(lines[1], "trace_id") {
		t.Errorf("line without span context has trace_id: %q", lines[1])
	}
}
