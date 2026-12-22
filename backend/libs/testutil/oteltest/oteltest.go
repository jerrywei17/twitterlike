// Package oteltest 在測試中記錄 OpenTelemetry span。
//
// 套件層級以 otel.Tracer 取得的 tracer 只會綁定第一次設定的全域 provider，
// 因此整個測試程式共用同一個 recorder；各測試以 trace ID 篩選自己的 span。
package oteltest

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/jerrywei17/twitterlike/backend/libs/observability"
)

var (
	once     sync.Once
	recorder *tracetest.SpanRecorder
)

// Recorder 設定全域 tracer provider（與正式環境相同的取樣規則）與 W3C 傳遞，回傳共用的 recorder。
func Recorder(t testing.TB) *tracetest.SpanRecorder {
	t.Helper()
	once.Do(func() {
		recorder = tracetest.NewSpanRecorder()
		otel.SetTracerProvider(sdktrace.NewTracerProvider(
			sdktrace.WithSpanProcessor(recorder),
			sdktrace.WithSampler(observability.Sampler()),
		))
		otel.SetTextMapPropagator(propagation.TraceContext{})
	})
	return recorder
}

// Start 開始一個代表「外部請求」的 server span（可以作為 trace 的根）。
func Start(t testing.TB, name string) (context.Context, trace.Span) {
	t.Helper()
	Recorder(t)
	return otel.Tracer("oteltest").Start(context.Background(), name, trace.WithSpanKind(trace.SpanKindServer))
}

// Ended 回傳屬於 traceID、已結束的 span。
func Ended(t testing.TB, traceID trace.TraceID) []sdktrace.ReadOnlySpan {
	t.Helper()
	var out []sdktrace.ReadOnlySpan
	for _, s := range Recorder(t).Ended() {
		if s.SpanContext().TraceID() == traceID {
			out = append(out, s)
		}
	}
	return out
}

// Find 回傳 traceID 中名稱為 name 的已結束 span。span 可能在呼叫端收到回應之後才結束
// （例如 server 在 defer 中結束 span），因此最多等 2 秒；仍找不到時讓測試失敗。
func Find(t testing.TB, traceID trace.TraceID, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		var names []string
		for _, s := range Ended(t, traceID) {
			if s.Name() == name {
				return s
			}
			names = append(names, s.Name())
		}
		if time.Now().After(deadline) {
			t.Fatalf("span %q not found in trace %s; have %q", name, traceID, names)
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}
