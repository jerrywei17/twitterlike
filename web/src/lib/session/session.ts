import "server-only";

import { cookies, headers } from "next/headers";
import { redirect } from "next/navigation";

import { ACCESS_COOKIE, REFRESH_COOKIE, clearTokens, needsRefresh, writeTokens } from "@/lib/session/cookies";
import { refreshTokens } from "@/lib/session/refresh";

export async function forwardedFor(): Promise<string | null> {
  return (await headers()).get("x-forwarded-for");
}

/**
 * Server Action 中取得有效的 access token（必要時續期並更新 cookie）。
 * 沒有登入或 refresh token 已失效時導向登入頁。
 */
export async function requireAccessToken(): Promise<string> {
  const store = await cookies();
  const at = store.get(ACCESS_COOKIE)?.value;
  if (at && !needsRefresh(at)) return at;

  const rt = store.get(REFRESH_COOKIE)?.value;
  if (!rt) redirect("/login");
  const tokens = await refreshTokens(rt, await forwardedFor());
  if (!tokens) {
    clearTokens(store);
    redirect("/login");
  }
  writeTokens(store, tokens);
  return tokens.accessToken;
}

/** 登入後要回到的頁面：只接受站內相對路徑，避免 open redirect。 */
export function safeNext(next: FormDataEntryValue | string | null | undefined): string {
  const s = typeof next === "string" ? next : "";
  return s.startsWith("/") && !s.startsWith("//") && !s.startsWith("/\\") ? s : "/home";
}
