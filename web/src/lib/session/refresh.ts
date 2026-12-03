import "server-only";

import { Code, ConnectError } from "@connectrpc/connect";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { serverClient } from "@/lib/api/server";
import type { Tokens } from "@/lib/session/cookies";

/**
 * 以 refresh token 換發 token，並對同一個 refresh token 做 single-flight。
 *
 * 後端每次續期都會輪替 refresh token，重用舊的會撤銷整個登入工作階段。
 * 同一個瀏覽器的並行請求（含多個分頁）會同時帶著同一個舊 refresh token 進來，
 * 因此同時只送一次 RefreshToken，其他請求共用結果；結果再保留一小段時間給稍晚才到的請求。
 *
 * 回傳 null 表示 refresh token 已無效（應清除 cookie、視為登出）。
 * 其他錯誤（例如後端暫時無法使用）直接丟出，不清除 cookie。
 */
export function refreshTokens(refreshToken: string, forwardedFor: string | null): Promise<Tokens | null> {
  sweep();
  const hit = inflight.get(refreshToken);
  if (hit) return hit.promise;

  const entry: Entry = { promise: doRefresh(refreshToken, forwardedFor), settledAt: undefined };
  inflight.set(refreshToken, entry);
  entry.promise.then(
    () => (entry.settledAt = Date.now()),
    () => inflight.delete(refreshToken), // 暫時性錯誤不保留，下一個請求可以重試
  );
  return entry.promise;
}

type Entry = { promise: Promise<Tokens | null>; settledAt: number | undefined };
const inflight = new Map<string, Entry>();
const KEEP_MS = 10_000;

function sweep() {
  const now = Date.now();
  for (const [k, v] of inflight) {
    if (v.settledAt !== undefined && now - v.settledAt > KEEP_MS) inflight.delete(k);
  }
}

async function doRefresh(refreshToken: string, forwardedFor: string | null): Promise<Tokens | null> {
  try {
    const res = await serverClient(AuthService, { forwardedFor }).refreshToken({ refreshToken });
    if (!res.tokens) return null;
    return res.tokens;
  } catch (err) {
    const code = ConnectError.from(err).code;
    if (code === Code.Unauthenticated || code === Code.InvalidArgument) return null;
    throw err;
  }
}
