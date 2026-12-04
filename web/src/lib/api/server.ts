import "server-only";

import { createClient, type Client, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-node";
import type { DescService } from "@bufbuild/protobuf";

import { gatewayUrl } from "@/lib/env";
import { tracingInterceptor } from "@/lib/api/tracing";

type Options = {
  /** 以使用者身分呼叫時帶入；公開頁 SSR 不帶（匿名）。 */
  accessToken?: string;
  /** 使用者的來源 IP 鏈，讓 gateway 依使用者 IP 限流。 */
  forwardedFor?: string | null;
};

/**
 * server 端（公開頁 SSR、Server Action）呼叫 gateway 的 client。
 * 用 JSON：這裡呼叫的都是擁有資料的服務本身（不經轉傳，不會因此少欄位，見 client.ts），
 * 而且結果會經 "use cache" 與 RSC 序列化，不帶 binary 才有的 unknown field 位元組。
 */
export function serverClient<T extends DescService>(service: T, opts: Options = {}): Client<T> {
  const interceptor: Interceptor = (next) => (req) => {
    if (opts.accessToken) req.header.set("Authorization", `Bearer ${opts.accessToken}`);
    if (opts.forwardedFor) req.header.set("X-Forwarded-For", opts.forwardedFor);
    return next(req);
  };
  const transport = createConnectTransport({
    baseUrl: gatewayUrl(),
    httpVersion: "1.1",
    interceptors: [tracingInterceptor, interceptor],
    defaultTimeoutMs: 10_000,
  });
  return createClient(service, transport);
}
