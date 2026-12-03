"use client";

import { createConnectTransport } from "@connectrpc/connect-web";

/** 瀏覽器端的 transport：一律打同源的 /api/connect，由 Next.js server 轉發到 gateway。 */
export const browserTransport = createConnectTransport({ baseUrl: "/api/connect" });

/** 公開頁判斷「可能已登入」：refresh token 是 httpOnly，看旗標 cookie。 */
export function maybeSignedIn(): boolean {
  return typeof document !== "undefined" && document.cookie.split("; ").some((c) => c === "signed_in=1");
}
