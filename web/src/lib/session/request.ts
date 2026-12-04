import "server-only";

import type { NextRequest, NextResponse } from "next/server";

import { ACCESS_COOKIE, REFRESH_COOKIE, clearTokens, needsRefresh, writeTokens } from "@/lib/session/cookies";
import { refreshTokens } from "@/lib/session/refresh";

/** 以 cookie 中的 session 轉發到 gateway 時要用的身分。 */
export type ForwardSession = {
  /** 沒有時以匿名身分轉發。 */
  accessToken?: string;
  /** 使用者的來源 IP 鏈：沿用前面代理（LB / ingress）給的 X-Forwarded-For。gateway 依 TrustedProxyHops 取出使用者 IP。 */
  forwardedFor: string | null;
  /** 續期或清除 session 時，把 cookie 寫進回應。 */
  applyCookies?: (res: NextResponse) => void;
};

/**
 * 從請求的 cookie 取得 access token，快過期時先續期。
 * refresh token 已失效時視為登出：以匿名身分繼續（公開資料照常可讀，需登入的 RPC 會回 unauthenticated），並清除 cookie。
 * 續期時後端暫時無法使用：回傳 null（呼叫端回 503，不清除 cookie）。
 */
export async function forwardSession(req: NextRequest): Promise<ForwardSession | null> {
  const forwardedFor = req.headers.get("x-forwarded-for");
  const accessToken = req.cookies.get(ACCESS_COOKIE)?.value;
  const refreshToken = req.cookies.get(REFRESH_COOKIE)?.value;

  if (refreshToken && needsRefresh(accessToken)) {
    try {
      const tokens = await refreshTokens(refreshToken, forwardedFor);
      if (tokens) return { accessToken: tokens.accessToken, forwardedFor, applyCookies: (res) => writeTokens(res.cookies, tokens) };
      return { forwardedFor, applyCookies: (res) => clearTokens(res.cookies) };
    } catch {
      return null;
    }
  }
  if (!refreshToken && accessToken && needsRefresh(accessToken)) return { forwardedFor };
  return { accessToken, forwardedFor };
}

/**
 * gateway 以 UNAUTHENTICATED 拒絕了尚未到期的 access token 時呼叫（例如帳號在 token 到期前被停權）：以 refresh token 換發一次。
 * - 換發成功：回傳新的 session，呼叫端以新 token 重送一次。
 * - refresh token 也已無效：回傳清除 cookie 的匿名 session（呼叫端回傳原本的 401）。不清除的話，
 *   瀏覽器仍帶著 refresh token cookie，被導向登入頁時又會被當成已登入而導回首頁。
 * - 沒有 refresh token、或後端暫時無法使用：回傳 null（呼叫端回傳原本的 401）。
 */
export async function refreshAfterRejection(req: NextRequest): Promise<ForwardSession | null> {
  const forwardedFor = req.headers.get("x-forwarded-for");
  const refreshToken = req.cookies.get(REFRESH_COOKIE)?.value;
  if (!refreshToken) return null;
  try {
    const tokens = await refreshTokens(refreshToken, forwardedFor);
    if (tokens) return { accessToken: tokens.accessToken, forwardedFor, applyCookies: (res) => writeTokens(res.cookies, tokens) };
    return { forwardedFor, applyCookies: (res) => clearTokens(res.cookies) };
  } catch {
    return null;
  }
}

/**
 * 請求的 Origin 是否就是瀏覽器連到的這個網站。
 * 不能用 req.nextUrl.origin：容器中（standalone、HOSTNAME=0.0.0.0）它是監聽位址 http://0.0.0.0:3000，不是使用者看到的網址。
 * 改以 Host（經 ingress 時為 X-Forwarded-Host）比對。跨站頁面無法在請求中自訂這些 header（需要 CORS preflight，這裡不允許）。
 */
export function isSameOrigin(req: NextRequest): boolean {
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
