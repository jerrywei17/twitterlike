import "server-only";

/** gateway 的叢集內部位址。只在 server 端讀取（執行期），同一個映像可部署到各環境。 */
export function gatewayUrl(): string {
  return (process.env.GATEWAY_INTERNAL_URL ?? "http://localhost:8080").replace(/\/$/, "");
}

export const isProduction = process.env.NODE_ENV === "production";
