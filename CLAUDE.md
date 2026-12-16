# CLAUDE.md

這是 monorepo：`backend/ web/ ios/ android/ deploy/ infra/ design-tokens/` 都是同一個 git repo 裡的子目錄（見 `README.md`）。

## 工作規則
- commit、branch、PR 都在這個 repo 做；commit 訊息用 scope 標出子系統，例如 `feat(web): ...`、`fix(backend/tweet): ...`。
- 跨子系統改動順序：先改 `backend/contracts/`（只新增、不破壞）→ 後端實作 → 各客戶端更新鎖定的 contract 版本並重新 codegen。可以放在同一個 PR。
- 不手改 codegen 產生的程式碼；改 contract 後重新產生。
- 設計值（顏色、字級、間距、圓角…）只在 `design-tokens/tokens/` 改；客戶端不寫死色碼與尺寸，也不手改複製進來的 token 產物。
- tag：contract 用 `contracts/vX.Y.Z`，design tokens 用 `design-tokens/vX.Y.Z`。

## 邊界
- web（Next.js）只經由 gateway 存取後端，不直連內部微服務。
- ios / android 只透過 codegen 產生的 API client 模組與後端溝通，經 `services/mobile-bff`。
- `backend/libs/` 只放基礎設施（log、tracing、auth middleware、config），不放業務邏輯；服務之間不共用資料庫。

## 環境
- 主要開發機是 WSL（Linux），無法 build iOS。
- 本機基礎設施：`docker compose up -d`（Postgres、Redis、Kafka、MinIO）。
