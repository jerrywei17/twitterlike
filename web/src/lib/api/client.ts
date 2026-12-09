"use client";

import { createConnectTransport } from "@connectrpc/connect-web";

/**
 * 瀏覽器端的 transport：一律打同源的 /api/connect，由 Next.js server 轉發到 gateway。
 *
 * 用 protobuf binary 而不是 JSON：timeline、notification 等服務會把 tweet／user 服務的訊息原樣轉傳，
 * 上游先部署了新欄位時，轉傳的服務還不認得，只能以 unknown field 保留。binary 會把它照原樣傳下來，
 * JSON 則會丟掉，客戶端就得等每個轉傳的服務都重新部署才拿得到新欄位。
 */
export const browserTransport = createConnectTransport({ baseUrl: "/api/connect", useBinaryFormat: true });

/** 公開頁判斷「可能已登入」：refresh token 是 httpOnly，看旗標 cookie。 */
export function maybeSignedIn(): boolean {
  return typeof document !== "undefined" && document.cookie.split("; ").some((c) => c === "signed_in=1");
}
