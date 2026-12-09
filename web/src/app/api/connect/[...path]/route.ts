import { NextResponse, type NextRequest } from "next/server";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { gatewayUrl } from "@/lib/env";
import { forwardSession, isSameOrigin, refreshAfterRejection, type ForwardSession } from "@/lib/session/request";

// 瀏覽器的 Connect 請求經由這裡轉發到 gateway：cookie 中的 access token 轉成 Authorization，必要時先續期。
// 哪些 RPC 可以對外、需要什麼權限由 gateway 的 policy 決定；這裡只額外擋下會收發 token 的 auth RPC。

/** 會收發 token 的 auth RPC：只能經 Server Action（src/lib/session/actions.ts）呼叫。 */
const TOKEN_METHODS = new Set(
  ["register", "login", "refreshToken", "logout", "signInWithGoogle", "linkGoogle", "verifyEmail", "deleteAccount"].map(
    (m) => `/${AuthService.typeName}/${AuthService.method[m as keyof typeof AuthService.method].name}`,
  ),
);

/** 瀏覽器只發 unary RPC，請求很小；媒體檔案走 presigned URL 直傳，不經過這裡。 */
const MAX_BODY_BYTES = 1 << 20;

const PROCEDURE = /^\/[a-z0-9_.]+\.[A-Za-z0-9_]+\/[A-Za-z0-9_]+$/;

const REQUEST_HEADERS = [
  "content-type",
  "connect-protocol-version",
  "connect-timeout-ms",
  "connect-accept-encoding",
  "connect-content-encoding",
  "x-request-id",
];
// traceparent 不照抄：轉發用的 fetch 由 OpenTelemetry instrumentation 產生 span 並帶上自己的 traceparent（見 src/instrumentation.ts）
const RESPONSE_HEADERS = ["content-type", "connect-content-encoding", "connect-accept-encoding", "retry-after", "x-request-id"];

export async function POST(req: NextRequest, ctx: RouteContext<"/api/connect/[...path]">) {
  const procedure = "/" + (await ctx.params).path.join("/");
  if (!PROCEDURE.test(procedure)) return connectError(404, "not_found", "unknown procedure");
  if (TOKEN_METHODS.has(procedure)) return connectError(404, "not_found", "procedure not available via this endpoint");

  // CSRF：只接受同源請求（cookie 另設 SameSite=Lax）。
  if (!isSameOrigin(req)) return connectError(403, "permission_denied", "cross-origin request");
  const contentType = req.headers.get("content-type") ?? "";
  if (!contentType.startsWith("application/json") && !contentType.startsWith("application/proto")) {
    return connectError(415, "invalid_argument", "unsupported content-type");
  }

  // 先讀完 body 再轉發：Node fetch 以串流 body 送出時，遇到 401 回應會丟出錯誤（undici 無法重送串流 body）。
  if (Number(req.headers.get("content-length") ?? 0) > MAX_BODY_BYTES) return connectError(413, "resource_exhausted", "request too large");
  const body = await req.arrayBuffer();
  if (body.byteLength > MAX_BODY_BYTES) return connectError(413, "resource_exhausted", "request too large");

  const session = await forwardSession(req);
  if (!session) return connectError(503, "unavailable", "session refresh failed");

  const res = await forward(req, procedure, body, session);
  // 尚未到期的 access token 被拒（例如帳號被停權）：換發一次後重送；這次已經換發過就不再重試。
  if (res.status === 401 && session.accessToken && !session.applyCookies) {
    const retry = await refreshAfterRejection(req);
    if (retry?.accessToken) {
      await res.body?.cancel();
      const again = await forward(req, procedure, body, retry);
      retry.applyCookies?.(again);
      return again;
    }
    retry?.applyCookies?.(res);
    return res;
  }
  session.applyCookies?.(res);
  return res;
}

/** 以 session 的身分把請求轉發到 gateway，回傳要給瀏覽器的回應（尚未寫入 cookie）。 */
async function forward(req: NextRequest, procedure: string, body: ArrayBuffer, session: ForwardSession): Promise<NextResponse> {
  const { accessToken, forwardedFor } = session;
  const headers = new Headers();
  for (const h of REQUEST_HEADERS) {
    const v = req.headers.get(h);
    if (v) headers.set(h, v);
  }
  if (accessToken) headers.set("authorization", `Bearer ${accessToken}`);
  if (forwardedFor) headers.set("x-forwarded-for", forwardedFor);

  let upstream: Response;
  try {
    upstream = await fetch(gatewayUrl() + procedure, {
      method: "POST",
      headers,
      body,
      signal: req.signal,
      cache: "no-store",
    });
  } catch (err) {
    if (req.signal.aborted) return connectError(499, "canceled", "client closed request");
    console.error("connect proxy: gateway request failed", procedure, err);
    return connectError(503, "unavailable", "gateway unreachable");
  }

  const resHeaders = new Headers();
  for (const h of RESPONSE_HEADERS) {
    const v = upstream.headers.get(h);
    if (v) resHeaders.set(h, v);
  }
  return new NextResponse(upstream.body, { status: upstream.status, headers: resHeaders });
}

function connectError(status: number, code: string, message: string) {
  return NextResponse.json({ code, message }, { status });
}
