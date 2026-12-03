"use server";

import { Code, ConnectError } from "@connectrpc/connect";
import { cookies } from "next/headers";
import { z } from "zod";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { serverClient } from "@/lib/api/server";
import { errorMessage } from "@/lib/api/errors";
import { REFRESH_COOKIE, clearTokens, writeTokens } from "@/lib/session/cookies";
import { forwardedFor, requireAccessToken, safeNext } from "@/lib/session/session";

// 會收發 token 的 auth RPC 只能在這裡（server 端）呼叫：token 只寫進 httpOnly cookie，不會出現在瀏覽器 JS 拿得到的回應中。
// /api/connect 會拒絕轉發這些 RPC。

// 成功時不在 server 端 redirect，而是回傳 next：client 先清除查詢快取（換了身分，舊資料不能再用）再導向。
export type FormState = { error?: string; email?: string; next?: string } | undefined;

const credentials = z.object({
  email: z.email("請輸入有效的 email。"),
  password: z.string().min(8, "密碼至少 8 個字元。").max(128, "密碼最多 128 個字元。"),
});

async function auth() {
  return serverClient(AuthService, { forwardedFor: await forwardedFor() });
}

export async function login(_: FormState, form: FormData): Promise<FormState> {
  const email = String(form.get("email") ?? "");
  const parsed = credentials.safeParse({ email, password: form.get("password") });
  if (!parsed.success) return { error: parsed.error.issues[0]?.message, email };

  try {
    const res = await (await auth()).login(parsed.data);
    writeTokens(await cookies(), res.tokens!);
  } catch (err) {
    const code = ConnectError.from(err).code;
    return { error: code === Code.Unauthenticated ? "email 或密碼錯誤。" : errorMessage(err), email };
  }
  return { next: safeNext(form.get("next")) };
}

export async function register(_: FormState, form: FormData): Promise<FormState> {
  const email = String(form.get("email") ?? "");
  const parsed = credentials.safeParse({ email, password: form.get("password") });
  if (!parsed.success) return { error: parsed.error.issues[0]?.message, email };

  try {
    const res = await (await auth()).register(parsed.data);
    writeTokens(await cookies(), res.tokens!);
  } catch (err) {
    const e = ConnectError.from(err);
    if (e.code === Code.AlreadyExists) return { error: "這個 email 已經註冊過了。", email };
    if (e.code === Code.InvalidArgument) return { error: "email 或密碼格式不正確。", email };
    return { error: errorMessage(err), email };
  }
  // 註冊時後端已自動寄出驗證碼。
  return { next: "/verify-email" };
}

export async function logout(): Promise<void> {
  const store = await cookies();
  const rt = store.get(REFRESH_COOKIE)?.value;
  if (rt) {
    try {
      await (await auth()).logout({ refreshToken: rt });
    } catch {
      // 後端撤銷失敗也照樣清除本機 cookie。
    }
  }
  clearTokens(store);
}

export type VerifyState = { error?: string; next?: string } | undefined;

export async function verifyEmail(_: VerifyState, form: FormData): Promise<VerifyState> {
  const code = String(form.get("code") ?? "").trim();
  if (!/^\d{6}$/.test(code)) return { error: "請輸入 6 位數驗證碼。" };

  const accessToken = await requireAccessToken();
  try {
    const res = await serverClient(AuthService, { accessToken, forwardedFor: await forwardedFor() }).verifyEmail({ code });
    // 回傳已驗證狀態的新 access token，立即替換。
    writeTokens(await cookies(), { accessToken: res.accessToken, accessTokenExpireTime: res.accessTokenExpireTime });
  } catch (err) {
    const e = ConnectError.from(err);
    if (e.code === Code.InvalidArgument) return { error: "驗證碼錯誤。" };
    if (e.code === Code.FailedPrecondition) return { error: "驗證碼已失效，請重新寄送。" };
    return { error: errorMessage(err) };
  }
  return { next: "/home" };
}
