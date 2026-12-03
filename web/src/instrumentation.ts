import { registerOTel } from "@vercel/otel";

/**
 * OpenTelemetry：Next.js 本身（請求、渲染、Route Handler）與 server 端對 gateway 的呼叫都會產生 span，
 * 並以 W3C traceparent 傳給 gateway，讓同一個請求在前後端是同一條 trace。
 *
 * 全部以標準環境變數設定（執行期讀取）：
 * - OTEL_EXPORTER_OTLP_ENDPOINT：OTel Collector；未設定時不匯出
 * - OTEL_SERVICE_NAME（預設 web）、OTEL_TRACES_SAMPLER／OTEL_TRACES_SAMPLER_ARG（取樣）、OTEL_SDK_DISABLED
 */
export function register() {
  const gateway = (process.env.GATEWAY_INTERNAL_URL ?? "http://localhost:8080").replace(/\/$/, "");
  registerOTel({
    serviceName: "web",
    instrumentationConfig: {
      // 只把 trace context 傳給 gateway，不外洩給其他網站
      fetch: { propagateContextUrls: [gateway] },
    },
  });
}
