"use server";

import { Code, ConnectError } from "@connectrpc/connect";
import { cookies } from "next/headers";
import { z } from "zod";

import { AuthService } from "@/gen/twitterlike/auth/v1/auth_pb";
import { serverClient } from "@/lib/api/server";
import { errorMessage } from "@/lib/api/errors";
import { REFRESH_COOKIE, clearTokens, writeTokens } from "@/lib/session/cookies";
import { isProduction } from "@/lib/env";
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

// ---- Google 登入 ----
// 瀏覽器以 Google Identity Services 取得 ID token，交給這裡的 Server Action 呼叫後端。
// nonce 由 server 產生並放在 httpOnly cookie：ID token 必須帶著這次產生的 nonce，防止被攔截的 token 重放。

const GOOGLE_NONCE_COOKIE = "g_nonce";

/** 產生這次 Google 登入用的 nonce（交給 GIS 的 initialize）。 */
export async function prepareGoogleSignIn(): Promise<string> {
  const nonce = Buffer.from(crypto.getRandomValues(new Uint8Array(24))).toString("base64url");
  (await cookies()).set(GOOGLE_NONCE_COOKIE, nonce, {
    httpOnly: true,
    secure: isProduction,
    sameSite: "lax",
    path: "/",
    maxAge: 10 * 60,
  });
  return nonce;
}

async function takeGoogleNonce(): Promise<string> {
  const store = await cookies();
  const nonce = store.get(GOOGLE_NONCE_COOKIE)?.value ?? "";
  store.delete(GOOGLE_NONCE_COOKIE);
  return nonce;
}

export type GoogleResult = { error?: string; next?: string };

function googleError(err: unknown): string {
  const e = ConnectError.from(err);
  switch (e.code) {
    case Code.AlreadyExists:
      return "這個 email 已經有帳號。請先用密碼登入，再到「設定」綁定 Google。";
    case Code.Unauthenticated:
    case Code.InvalidArgument:
    case Code.PermissionDenied:
      return "Google 登入失敗，請再試一次。";
    case Code.FailedPrecondition:
      return "無法綁定：這個 Google 帳號的 email 與目前帳號不同，請先驗證目前帳號的 email。";
    case Code.Unimplemented:
      return "目前未開放 Google 登入。";
    default:
      return errorMessage(err);
  }
}

export async function signInWithGoogle(credential: string, next: string): Promise<GoogleResult> {
  const nonce = await takeGoogleNonce();
  if (!credential || !nonce) return { error: "Google 登入失敗，請再試一次。" };
  try {
    const res = await (await auth()).signInWithGoogle({ idToken: credential, nonce });
    writeTokens(await cookies(), res.tokens!);
    // 新帳號先到設定頁確認顯示名稱與使用者名稱（系統配發的 handle 是隨機的）
    return { next: res.newUser ? "/settings" : safeNext(next) };
  } catch (err) {
    return { error: googleError(err) };
  }
}

/** 把 Google 帳號綁定到目前登入的帳號。成功時換上反映最新 email 驗證狀態的 access token。 */
export async function linkGoogle(credential: string): Promise<{ error?: string }> {
  const nonce = await takeGoogleNonce();
  if (!credential || !nonce) return { error: "Google 驗證失敗，請再試一次。" };
  const accessToken = await requireAccessToken();
  try {
    const res = await serverClient(AuthService, { accessToken, forwardedFor: await forwardedFor() }).linkGoogle({
      idToken: credential,
      nonce,
    });
    writeTokens(await cookies(), { accessToken: res.accessToken, accessTokenExpireTime: res.accessTokenExpireTime });
  } catch (err) {
    return { error: googleError(err) };
  }
  return {};
}

export type ResetRequestState = { error?: string; sentTo?: string; email?: string } | undefined;

/** 寄出重設密碼連結。不論帳號是否存在，後端都回成功（避免被用來探測 email 是否註冊過）。 */
export async function requestPasswordReset(_: ResetRequestState, form: FormData): Promise<ResetRequestState> {
  const email = String(form.get("email") ?? "").trim();
  const parsed = z.email("請輸入有效的 email。").safeParse(email);
  if (!parsed.success) return { error: parsed.error.issues[0]?.message, email };
  try {
    await (await auth()).requestPasswordReset({ email: parsed.data });
  } catch (err) {
    return { error: errorMessage(err), email };
  }
  return { sentTo: parsed.data };
}

export type ResetState = { error?: string; invalidLink?: boolean; next?: string } | undefined;

const newPassword = z.string().min(8, "密碼至少 8 個字元。").max(128, "密碼最多 128 個字元。");

/** 以重設連結的 token 設定新密碼。成功後所有登入都被登出，因此也清除這個瀏覽器的 cookie。 */
export async function resetPassword(_: ResetState, form: FormData): Promise<ResetState> {
  const token = String(form.get("token") ?? "");
  const password = String(form.get("password") ?? "");
  if (!token) return { invalidLink: true };
  const parsed = newPassword.safeParse(password);
  if (!parsed.success) return { error: parsed.error.issues[0]?.message };
  if (password !== form.get("confirm")) return { error: "兩次輸入的密碼不一致。" };
  try {
    await (await auth()).resetPassword({ token, newPassword: parsed.data });
  } catch (err) {
    if (ConnectError.from(err).code === Code.InvalidArgument) return { invalidLink: true };
    return { error: errorMessage(err) };
  }
  clearTokens(await cookies());
  return { next: "/login?reset=1" };
}

export type DeleteAccountResult = { error?: string; next?: string };

/**
 * 永久刪除目前的帳號。需再次確認身分：有密碼的帳號給 password；只用 Google 登入的帳號給新取得的 Google ID token。
 * 成功後清除這個瀏覽器的 cookie（後端已撤銷所有 refresh token）。
 */
export async function deleteAccount(input: { password?: string; googleCredential?: string }): Promise<DeleteAccountResult> {
  const viaGoogle = !!input.googleCredential;
  const nonce = viaGoogle ? await takeGoogleNonce() : "";
  if (!viaGoogle && !input.password) return { error: "請輸入密碼。" };
  if (viaGoogle && !nonce) return { error: "Google 驗證失敗，請再試一次。" };
  const accessToken = await requireAccessToken();
  try {
    await serverClient(AuthService, { accessToken, forwardedFor: await forwardedFor() }).deleteAccount(
      viaGoogle ? { googleIdToken: input.googleCredential, googleNonce: nonce } : { password: input.password },
    );
  } catch (err) {
    if (ConnectError.from(err).code === Code.PermissionDenied)
      return { error: viaGoogle ? "Google 驗證失敗：請使用綁定這個帳號的 Google 帳號。" : "密碼錯誤。" };
    return { error: errorMessage(err) };
  }
  clearTokens(await cookies());
  return { next: "/?deleted=1" };
}
