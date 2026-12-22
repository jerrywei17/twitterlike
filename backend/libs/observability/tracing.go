package observability

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"connectrpc.com/connect"
	"connectrpc.com/otelconnect"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// SetupTracing 設定 OpenTelemetry tracing，回傳關閉函式（送出緩衝中的 span）。
//
// 一律設定 W3C trace context 傳遞，讓 trace 經過本服務時不會斷掉。
// 只有設定了 OTEL_EXPORTER_OTLP_ENDPOINT 或 OTEL_EXPORTER_OTLP_TRACES_ENDPOINT 時才會記錄並輸出 span（OTLP/HTTP）；
// 其餘 OTLP 設定（headers、timeout）與額外的資源屬性（OTEL_RESOURCE_ATTRIBUTES）依 OpenTelemetry 的標準環境變數。
// service.version 取自 SERVICE_VERSION（部署時設為 image tag）。
//
// 取樣固定為 Sampler（不讀 OTEL_TRACES_SAMPLER）：沿用上游的取樣決定；沒有上游時，
// 只有 server、consumer、internal span 可以開始新的 trace。背景工作（outbox relay 輪詢、排程）
// 發出的 DB、Redis、RPC 呼叫因此不會各自變成一條 trace。
func SetupTracing(ctx context.Context, service string) (shutdown func(context.Context) error, err error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil
	}

	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("observability: otlp exporter: %w", err)
	}
	attrs := []attribute.KeyValue{attribute.String("service.name", service)}
	if v := os.Getenv("SERVICE_VERSION"); v != "" {
		attrs = append(attrs, attribute.String("service.version", v))
	}
	res, err := resource.New(ctx, resource.WithFromEnv(), resource.WithAttributes(attrs...))
	if err != nil && !errors.Is(err, resource.ErrPartialResource) {
		return nil, fmt.Errorf("observability: resource: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(time.Second)),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(Sampler()),
	)
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

// Sampler 見 SetupTracing。
func Sampler() sdktrace.Sampler { return sdktrace.ParentBased(noClientRoots{}) }

// noClientRoots 是沒有上游 span 時的取樣規則：client、producer span 不開始新的 trace。
type noClientRoots struct{}

func (noClientRoots) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	ts := trace.SpanContextFromContext(p.ParentContext).TraceState()
	if p.Kind == trace.SpanKindClient || p.Kind == trace.SpanKindProducer {
		return sdktrace.SamplingResult{Decision: sdktrace.Drop, Tracestate: ts}
	}
	return sdktrace.SamplingResult{Decision: sdktrace.RecordAndSample, Tracestate: ts}
}

func (noClientRoots) Description() string { return "NoClientRoots" }

// ShutdownTracing 以最多 5 秒呼叫 SetupTracing 回傳的 shutdown，供 main 以 defer 使用。
func ShutdownTracing(shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = shutdown(ctx)
}

var rpcInterceptor = sync.OnceValue(func() connect.Interceptor {
	i, err := otelconnect.NewInterceptor(
		// 內部服務只由 gateway 與其他內部服務呼叫，沿用呼叫端的 trace。
		// 對外的信任邊界在 gateway（見 services/gateway 的 TRACING_TRUST_INCOMING）。
		otelconnect.WithTrustRemote(),
		otelconnect.WithoutMetrics(),
	)
	if err != nil {
		// 只有在建立 metrics 時會失敗，而 metrics 已關閉。
		panic(fmt.Sprintf("observability: otelconnect: %v", err))
	}
	return i
})

// RPCInterceptor 為 Connect handler 與 client 產生 span 並傳遞 trace context。
// 請放在 connect.WithInterceptors 的第一個，讓 span 涵蓋其他 interceptor（例如 authctx）。
func RPCInterceptor() connect.Interceptor { return rpcInterceptor() }
