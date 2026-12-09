# 後端技術文件：技術棧與架構

> 狀態：草案 v0.1（2026-12）
> 範圍：`twitterlike/backend` monorepo。跨 repo 協作原則見 workspace README。

## 1. 目標與限制

- 類 Twitter 服務：發文、追蹤、首頁 timeline、通知、媒體、搜尋。
- 讀遠多於寫；timeline 讀取延遲是最關鍵的效能指標。
- 客戶端：Next.js（SSR）、原生 iOS、原生 Android。原生 App 舊版本會長期存在 → **API 必須長期向後相容**。
- 小團隊起步：優先選擇**少而成熟**的元件，避免需要專人維運的系統。

## 2. 技術棧總覽

| 領域 | 選擇 | 理由（摘要） |
|---|---|---|
| 語言 | **Go**（最新穩定版，`go.mod` 統一版本） | 併發模型適合 I/O 密集服務、單一 binary 部署、工具鏈完整 |
| 模組結構 | **單一 Go module**（repo 根目錄一個 `go.mod`） | 所有服務同一套依賴版本，改 `libs/` 一個 PR 完成；不需 `go.work` 管理多模組 |
| API 定義 | **Protobuf + buf**（lint / breaking / generate） | 單一事實來源，可產生 Go、TS、Swift、Kotlin |
| RPC 框架 | **Connect（connectrpc.com）** | 同一份 handler 同時支援 gRPC、gRPC-Web、HTTP/JSON；官方有 connect-es、connect-swift、connect-kotlin，三個客戶端都能用 |
| 一般 HTTP | 標準庫 `net/http`（`ServeMux` 路由樣式） | 給 webhook、健康檢查、媒體上傳 callback 等非 RPC 路徑 |
| 資料庫 | **PostgreSQL** | 關聯資料（使用者、貼文、追蹤關係）主力，生態成熟 |
| DB 存取 | **pgx/v5 + sqlc** | 手寫 SQL、編譯期產生型別安全的 Go 程式碼；不用 ORM |
| Migration | **goose** | 簡單、SQL 檔即 migration，可嵌入 binary |
| 快取 / 計數 | **Redis**（go-redis/v9） | timeline 快取、按讚/轉推計數、rate limit、session |
| 事件串流 | **Kafka**（franz-go） | 服務間非同步事件（發文 → fan-out、通知、搜尋索引）；事件 schema 也用 Protobuf |
| 物件儲存 | **S3 相容**（本機 MinIO） | 媒體檔；客戶端用 presigned URL 直傳，前面接 CDN |
| 搜尋 | 第一階段 PostgreSQL 全文檢索 → 第二階段 **OpenSearch** | 先避免多維運一套叢集，量起來再換 |
| ID | **Snowflake 式 64-bit ID**（`libs/idgen`） | 時間可排序、分散產生、適合 timeline 分頁游標 |
| 認證 | 自建 auth 服務：短效 **JWT access token** + 可撤銷 refresh token；OAuth（Google、Apple） | gateway 以 JWKS 驗章；iOS 有第三方登入時必須提供 Sign in with Apple |
| 設定 | 環境變數（`caarlos0/env`） | 12-factor，k8s 友善 |
| 日誌 | 標準庫 **`log/slog`**（JSON 輸出） | 不需第三方 logger |
| 可觀測性 | **OpenTelemetry**（trace、metrics）→ OTel Collector → Grafana 系列（Tempo / Prometheus / Loki） | 廠商中立，之後可換 SaaS |
| 測試 | 標準庫 `testing` + `go-cmp`；整合測試用 **testcontainers-go** | 整合測試對真的 Postgres / Redis / Kafka |
| 靜態檢查 | **golangci-lint**、**govulncheck**、`buf lint`、`buf breaking` | CI 必跑 |
| 依賴注入 | **手動組裝**（在 `main.go` 明確 new） | 不用 wire / fx，啟動流程一眼看得懂 |
| 容器 | 共用多階段 Dockerfile（`ARG SERVICE`）→ distroless 映像 | 每個服務一個映像，不必每個服務各寫 Dockerfile |
| 部署 | Kubernetes + 共用 Helm chart；ArgoCD 讀 `twitterlike/deploy` | GitOps，部署歷史即 git 歷史 |
| CI | GitHub Actions；依變動路徑 + `go list -deps` 計算受影響服務 | 只建置、測試、發布有變的服務 |

## 3. 服務切分

| 服務 | 職責 | 資料 |
|---|---|---|
| `gateway` | 對外入口：JWT 驗證、rate limit、聚合 API 給 web | 無（讀 Redis 做限流） |
| `mobile-bff` | App 專用 API，負責舊版 App 相容 | 無 |
| `auth` | 註冊、登入、OAuth、token 簽發與撤銷 | Postgres（帳號憑證、refresh token） |
| `user` | 個人檔案、設定 | Postgres |
| `graph` | 追蹤 / 封鎖 / 靜音關係 | Postgres（之後視規模考慮專用儲存） |
| `tweet` | 發文、回覆、轉推、按讚 | Postgres + Redis 計數 |
| `timeline` | 首頁 timeline 組裝與快取 | Redis |
| `fanout` | 消費發文事件，寫入追蹤者的 timeline 快取（程式碼在 `services/timeline/cmd/fanout`，獨立部署） | 無（寫 Redis） |
| `notification` | 通知產生、推播（APNs / FCM） | Postgres |
| `media` | presigned 上傳、轉檔、縮圖（頭像、貼文圖片） | S3 + Postgres（metadata） |
| `search` | 貼文 / 使用者搜尋 | 第一階段 Postgres FTS，之後 OpenSearch |

原則：
- **每個服務擁有自己的資料**，不跨服務讀寫別人的資料表；需要就透過 RPC 或事件。
- 起步時可以共用同一個 Postgres **叢集**，但每個服務一個獨立 **database / schema 與帳號**，之後要拆開只是換連線字串。
- MVP 階段可以只部署部分服務（例如 `user` + `graph` 先合併部署），只要程式碼邊界維持清楚。

## 4. 關鍵設計

### 4.1 Timeline：混合式 fan-out
- 一般使用者發文：`tweet` 寫入 DB → 發 `TweetCreated` 事件 → `fanout` 把 tweet ID 推入每位追蹤者的 Redis timeline（sorted set，只存 ID，保留最近 N 則）。
- 大帳號（追蹤者超過門檻）不做 fan-out；讀取時由 `timeline` 把大帳號的近期貼文即時合併進來。
- 讀取：`timeline` 取 ID 列表 → 批次向 `tweet`、`user` 取資料（hydrate）→ 回傳。分頁使用 Snowflake ID 當游標。

### 4.2 事件與一致性
- 寫 DB 與發事件使用 **Transactional Outbox**：同一個交易寫入業務資料與 outbox 表，再由 relay 送進 Kafka，避免「寫成功但事件遺失」。
- 消費端必須**冪等**（以事件 ID 去重）。
- 事件 schema 放在 `contracts/twitterlike/events/v1/`，同樣受 `buf breaking` 保護。

### 4.3 API 相容性
- `contracts/` 只新增欄位與 RPC，不改型別、不重用欄位編號；刪除前先標 `deprecated`。
- 對外 API 版本放在 package 名稱（`twitterlike.tweet.v1`），破壞性改版開 `v2` 並與 `v1` 並存。

### 4.4 服務間呼叫
- 內部一律 Connect（gRPC 協定），設定 timeout，以 context 傳遞截止時間。
- 使用者身分由 gateway 驗證後，以 metadata 往下傳；內部服務不重新驗 JWT。
- 之後導入 service mesh（或 mTLS）做服務間加密與身分驗證。

## 5. 目錄結構

```
backend/
├─ go.mod
├─ buf.yaml  buf.gen.yaml
├─ contracts/
│  ├─ twitterlike/<service>/v1/*.proto   # 對外與內部 API
│  └─ twitterlike/events/v1/*.proto      # Kafka 事件
├─ gen/                                  # buf 產生的 Go 程式碼（commit 進 repo）
├─ services/
│  └─ tweet/
│     ├─ cmd/tweet/main.go               # 組裝依賴、啟動
│     ├─ internal/
│     │  ├─ handler/                     # Connect handler（API 層）
│     │  ├─ service/                     # 業務邏輯
│     │  └─ store/                       # sqlc 產生的查詢 + repository
│     ├─ queries/*.sql                   # sqlc 輸入
│     └─ migrations/*.sql                # goose
├─ libs/                                 # 只放基礎設施
│  ├─ idgen/  observability/  authctx/  jwtauth/  config/  server/  pgxutil/  kafkax/  redisx/  rpcclient/  pagetoken/  tombstone/  outbox/  inbox/  consumer/  testutil/
├─ deploy/Dockerfile                     # 共用，ARG SERVICE（與 CMD：一個服務多個執行檔時）
├─ docker-compose.services.yml           # （規劃中）給 workspace compose include
└─ docs/
   ├─ tech-stack.md                      # 本文件
   └─ adr/                               # （規劃中）架構決策紀錄
```

規則：`services/A/internal` 不可被 `services/B` import（Go 的 `internal` 機制強制）；共用的只有 `libs/` 與 `gen/`。

## 6. 開發流程與品質

- 本機：workspace 的 `docker compose up -d` 起基礎設施，服務用 `go run ./services/<name>/cmd/<name>`。
- 程式碼產生：`buf generate`、`sqlc generate`，產物 commit；CI 檢查重新產生後無 diff。
- CI 必過：`go build ./...`、`go test ./...`、golangci-lint、govulncheck、`buf lint`、`buf breaking --against main`。
- 合併 `contracts/` 後打 tag `contracts/vX.Y.Z`，並把 spec 打包發布到 GitHub Release 給客戶端 repo 使用。

## 7. 待決事項

- 雲端供應商（影響託管 Postgres / Kafka / Redis 的選擇；小團隊建議優先用託管服務）。
- 推播與 Email 供應商。
- 大帳號 fan-out 門檻與 timeline 快取保留長度（待壓測後決定）。
- 內容審核、反垃圾機制。
