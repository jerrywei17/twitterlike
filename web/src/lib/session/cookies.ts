import "server-only";

import { timestampMs, type Timestamp } from "@bufbuild/protobuf/wkt";

import { isProduction } from "@/lib/env";

/** access token（JWT）。 */
export const ACCESS_COOKIE = "at";
/** refresh token。 */
export const REFRESH_COOKIE = "rt";
/**
 * 不含任何秘密、JS 可讀的旗標，讓 client 知道「可能已登入」（例如公開頁決定要不要以自己的身分重新取資料）。
 * 真正是否登入仍以 API 回應為準。
 */
export const SIGNED_IN_COOKIE = "signed_in";

/** cookies()（Server Action）與 NextResponse.cookies（Route Handler）共通的介面。 */
export type CookieWriter = {
  set(name: string, value: string, options: CookieOptions): unknown;
};
type CookieOptions = {
  httpOnly?: boolean;
  secure?: boolean;
  sameSite?: "lax" | "strict" | "none";
  path?: string;
  maxAge?: number;
};

export type Tokens = {
  accessToken: string;
  accessTokenExpireTime?: Timestamp;
  refreshToken?: string;
  refreshTokenExpireTime?: Timestamp;
};

const base = { secure: isProduction, sameSite: "lax", path: "/" } as const;

function maxAgeUntil(ts: Timestamp | undefined, fallbackSeconds: number): number {
  if (!ts) return fallbackSeconds;
  return Math.max(0, Math.floor((timestampMs(ts) - Date.now()) / 1000));
}

export function writeTokens(store: CookieWriter, t: Tokens): void {
  store.set(ACCESS_COOKIE, t.accessToken, { ...base, httpOnly: true, maxAge: maxAgeUntil(t.accessTokenExpireTime, 15 * 60) });
  if (t.refreshToken) {
    const maxAge = maxAgeUntil(t.refreshTokenExpireTime, 30 * 24 * 3600);
    store.set(REFRESH_COOKIE, t.refreshToken, { ...base, httpOnly: true, maxAge });
    store.set(SIGNED_IN_COOKIE, "1", { ...base, httpOnly: false, maxAge });
  }
}

export function clearTokens(store: CookieWriter): void {
  for (const name of [ACCESS_COOKIE, REFRESH_COOKIE, SIGNED_IN_COOKIE]) {
    store.set(name, "", { ...base, httpOnly: name !== SIGNED_IN_COOKIE, maxAge: 0 });
  }
}

/** 讀 JWT 的 exp（毫秒）。只用來判斷何時續期，不做驗章（驗章由 gateway 負責）。 */
export function jwtExpiryMs(jwt: string): number | null {
  const payload = jwt.split(".")[1];
  if (!payload) return null;
  try {
    const { exp } = JSON.parse(Buffer.from(payload, "base64url").toString("utf8")) as { exp?: unknown };
    return typeof exp === "number" ? exp * 1000 : null;
  } catch {
    return null;
  }
}

/** access token 剩不到這麼久就先續期，避免轉發途中過期。 */
const REFRESH_MARGIN_MS = 60_000;

export function needsRefresh(accessToken: string | undefined): boolean {
  if (!accessToken) return true;
  const exp = jwtExpiryMs(accessToken);
  return exp === null || exp - Date.now() < REFRESH_MARGIN_MS;
}
