import { defineConfig, devices } from "@playwright/test";

// E2E 對真的後端跑：先在 workspace `docker compose up -d`，並依 backend README 啟動各服務與 gateway。
// web 預設以 production build 啟動（與正式環境的渲染行為一致）；已在跑的話直接沿用。
export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? "github" : "list",
  use: {
    baseURL: process.env.E2E_BASE_URL ?? "http://localhost:3000",
    trace: "retain-on-failure",
    locale: "zh-TW",
  },
  projects: [
    { name: "desktop", use: { ...devices["Desktop Chrome"] } },
    { name: "mobile", use: { ...devices["Pixel 7"] } },
  ],
  webServer: [
    {
      command: "pnpm build && pnpm start -p 3000",
      url: "http://localhost:3000/login",
      reuseExistingServer: true,
      timeout: 180_000,
    },
    // Google 登入測試用的假 Google（見 e2e/google.spec.ts）
    { command: "node e2e/fake-google/server.mjs", url: "http://localhost:9876/certs", reuseExistingServer: true },
  ],
});
