// 存活檢查（Kubernetes liveness / readiness）。只確認 Node 程序能回應，不呼叫 gateway：
// 後端暫時無法使用時 web 仍應活著（公開頁可回錯誤頁、已快取的內容照常提供）。
export function GET() {
  return new Response("ok", { headers: { "content-type": "text/plain", "cache-control": "no-store" } });
}
