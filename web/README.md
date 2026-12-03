# twitterlike/web

Next.js（SSR + CSR 混合），PC 與 mobile web 共用同一個 app（RWD）。整體架構見 workspace repo（`twitterlike/workspace`）的 README；技術選擇與架構見 [docs/tech-stack.md](docs/tech-stack.md)。

- Next.js server 端即 web BFF，只經由 gateway 的叢集內部位址存取後端
- 公開頁（個人頁）SSR；需要登入的頁面只在瀏覽器渲染
- API client 由鎖定版本的 `contracts` codegen 產生，產物 commit 進 repo，不手改；設計值來自 `design-tokens`

## 開發

```bash
# workspace 根目錄：基礎設施
docker compose up -d
# backend/：依 backend README 啟動各服務與 gateway（make run-auth、run-user… run-gateway）

cp .env.example .env.local   # GATEWAY_INTERNAL_URL
pnpm install
pnpm dev                     # http://localhost:3000
```

| 指令 | 用途 |
|---|---|
| `pnpm codegen` | 依 `contracts.version` 重新產生 `src/gen/` |
| `pnpm tokens` | 依 `design-tokens.version` 更新 `src/styles/tokens.css` |
| `pnpm check` | Prettier、ESLint、型別檢查 |
| `pnpm build` | production build |
| `pnpm e2e` | Playwright E2E（需後端在跑，gateway 以 `RATE_LIMIT_ENABLED=false` 啟動；見 docs §6） |
