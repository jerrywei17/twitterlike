import "server-only";

/** gateway 的叢集內部位址。只在 server 端讀取（執行期），同一個映像可部署到各環境。 */
export function gatewayUrl(): string {
  return (process.env.GATEWAY_INTERNAL_URL ?? "http://localhost:8080").replace(/\/$/, "");
}

export const isProduction = process.env.NODE_ENV === "production";

/**
 * Google OAuth client ID（Web）。未設定時不提供 Google 登入。
 * 執行期讀取：呼叫端須在 Suspense 內先 `await connection()`，否則會在 build 時被寫進預先產生的頁面。
 */
export function googleClientId(): string {
  return process.env.GOOGLE_CLIENT_ID ?? "";
}
