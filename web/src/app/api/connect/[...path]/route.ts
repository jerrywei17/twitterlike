import { NextResponse, type NextRequest } from "next/server";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { gatewayUrl } from "@/lib/env";
import { ACCESS_COOKIE, REFRESH_COOKIE, clearTokens, needsRefresh, writeTokens } from "@/lib/session/cookies";
import { refreshTokens } from "@/lib/session/refresh";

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

  const forwardedFor = forwardedChain(req);
  let accessToken = req.cookies.get(ACCESS_COOKIE)?.value;
  const refreshToken = req.cookies.get(REFRESH_COOKIE)?.value;
  let cookieUpdate: ((res: NextResponse) => void) | undefined;

  if (refreshToken && needsRefresh(accessToken)) {
    try {
      const tokens = await refreshTokens(refreshToken, forwardedFor);
      if (tokens) {
        accessToken = tokens.accessToken;
        cookieUpdate = (res) => writeTokens(res.cookies, tokens);
      } else {
        // refresh token 已失效：視為登出，以匿名身分繼續（公開資料照常可讀，需登入的 RPC 會回 unauthenticated）。
        accessToken = undefined;
        cookieUpdate = (res) => clearTokens(res.cookies);
      }
    } catch {
      return connectError(503, "unavailable", "session refresh failed");
    }
  } else if (!refreshToken && accessToken && needsRefresh(accessToken)) {
    accessToken = undefined;
  }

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
  const res = new NextResponse(upstream.body, { status: upstream.status, headers: resHeaders });
  cookieUpdate?.(res);
  return res;
}

/**
 * 請求的 Origin 是否就是瀏覽器連到的這個網站。
 * 不能用 req.nextUrl.origin：容器中（standalone、HOSTNAME=0.0.0.0）它是監聽位址 http://0.0.0.0:3000，不是使用者看到的網址。
 * 改以 Host（經 ingress 時為 X-Forwarded-Host）比對。跨站頁面無法在請求中自訂這些 header（需要 CORS preflight，這裡不允許）。
 */
function isSameOrigin(req: NextRequest): boolean {
  const origin = req.headers.get("origin");
  if (!origin) return false;
  let originHost: string;
  try {
    originHost = new URL(origin).host;
  } catch {
    return false;
  }
  const host = req.headers.get("x-forwarded-host")?.split(",")[0]?.trim() || req.headers.get("host");
  return !!host && originHost === host;
}

/** 使用者的來源 IP 鏈：沿用前面代理（LB / ingress）給的 X-Forwarded-For。gateway 依 TrustedProxyHops 取出使用者 IP。 */
function forwardedChain(req: NextRequest): string | null {
  return req.headers.get("x-forwarded-for");
}

function connectError(status: number, code: string, message: string) {
  return NextResponse.json({ code, message }, { status });
}
