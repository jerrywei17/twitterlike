import { fileURLToPath } from "node:url";

import { defineConfig } from "vitest/config";

// 單元測試：純邏輯與 Route Handler，在 Node 環境執行。畫面與整體流程由 Playwright E2E 驗證。
export default defineConfig({
  resolve: {
    alias: {
      "@/": fileURLToPath(new URL("./src/", import.meta.url)),
      // server-only 在非 react-server 環境 import 會丟錯；測試中換成空模組
      "server-only": fileURLToPath(new URL("./test/empty.ts", import.meta.url)),
    },
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}"],
    environment: "node",
    restoreMocks: true,
  },
});
