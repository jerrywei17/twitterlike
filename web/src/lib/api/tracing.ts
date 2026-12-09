import { SpanKind, SpanStatusCode, context, propagation, trace } from "@opentelemetry/api";
import { ConnectError, type Interceptor } from "@connectrpc/connect";

const tracer = trace.getTracer("web");

/**
 * server 端 Connect 呼叫的 client span，並把 traceparent 放進請求 header。
 * connect-node 走 Node 的 http 模組，不經過 fetch，所以 @vercel/otel 的 fetch instrumentation 管不到，在這裡補上。
 * 未啟用 OpenTelemetry 時 API 是 no-op：不產生 span、不加 header。
 */
export const tracingInterceptor: Interceptor = (next) => (req) =>
  tracer.startActiveSpan(
    `${req.service.typeName}/${req.method.name}`,
    {
      kind: SpanKind.CLIENT,
      attributes: { "rpc.system": "connect_rpc", "rpc.service": req.service.typeName, "rpc.method": req.method.name },
    },
    async (span) => {
      propagation.inject(context.active(), req.header, { set: (h, k, v) => h.set(k, v) });
      try {
        return await next(req);
      } catch (err) {
        const e = ConnectError.from(err);
        span.setAttribute("rpc.connect_rpc.error_code", String(e.code));
        span.setStatus({ code: SpanStatusCode.ERROR, message: e.rawMessage });
        throw err;
      } finally {
        span.end();
      }
    },
  );
