import { context, propagation, trace } from "@opentelemetry/api";
import { W3CTraceContextPropagator } from "@opentelemetry/core";
import { InMemorySpanExporter, SimpleSpanProcessor, TracerProvider } from "@opentelemetry/sdk-trace";
import { AsyncLocalStorageContextManager } from "@opentelemetry/context-async-hooks";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";

import { UserService } from "@/gen/twitterlike/user/v1/user_pb";
import { tracingInterceptor } from "@/lib/api/tracing";

const exporter = new InMemorySpanExporter();

beforeAll(() => {
  trace.setGlobalTracerProvider(new TracerProvider({ spanProcessors: [new SimpleSpanProcessor({ exporter })] }));
  propagation.setGlobalPropagator(new W3CTraceContextPropagator());
  context.setGlobalContextManager(new AsyncLocalStorageContextManager().enable());
});
afterAll(() => {
  trace.disable();
  propagation.disable();
  context.disable();
});
beforeEach(() => exporter.reset());

/** 最小的 Connect unary 請求，只有 interceptor 用到的欄位。 */
function fakeRequest() {
  return { service: UserService, method: UserService.method.getMe, header: new Headers() } as unknown as Parameters<
    ReturnType<typeof tracingInterceptor>
  >[0];
}

describe("tracingInterceptor", () => {
  it("建立 client span，並以 traceparent 把同一條 trace 傳給 gateway", async () => {
    const req = fakeRequest();
    await tracingInterceptor(async () => ({ stream: false, header: new Headers(), trailer: new Headers(), message: {} }) as never)(req);

    const [span] = exporter.getFinishedSpans();
    expect(span?.name).toBe("twitterlike.user.v1.UserService/GetMe");
    expect(span?.attributes["rpc.system"]).toBe("connect_rpc");
    const tp = req.header.get("traceparent");
    expect(tp).toMatch(/^00-[0-9a-f]{32}-[0-9a-f]{16}-0[01]$/);
    expect(tp).toContain(span!.spanContext().traceId);
    expect(tp).toContain(span!.spanContext().spanId);
  });

  it("錯誤時 span 標示為錯誤並記錄 Connect 錯誤碼，錯誤照常往外丟", async () => {
    const call = tracingInterceptor(async () => {
      throw new ConnectError("nope", Code.NotFound);
    });
    await expect(call(fakeRequest())).rejects.toThrow("nope");
    const [span] = exporter.getFinishedSpans();
    expect(span?.status.code).toBe(2);
    expect(span?.attributes["rpc.connect_rpc.error_code"]).toBe(String(Code.NotFound));
  });
});
