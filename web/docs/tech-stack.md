# Web 技術文件：技術棧與架構

> 狀態：草案 v0.1（2026-12）
> 範圍：`twitterlike/web`。跨 repo 協作原則見 workspace README；後端 API 與行為見 `twitterlike/backend` 的 README 與 `docs/tech-stack.md`。

## 1. 目標與限制

- 同一個 Next.js app 服務 PC 與 mobile web（RWD），不另做 m. 站。
- **公開頁面要能被搜尋引擎與連結預覽讀到**：個人頁（`/<handle>`）、單則貼文（`/<handle>/status/<id>`）需 SSR 並輸出 metadata / OG 標籤。
- 登入後的互動（首頁 timeline、按讚、發文、通知）以 CSR 為主，追求即時回饋（樂觀更新、無限捲動）。
- 邊界：Next.js server 端即 **web BFF**，只經由 gateway 的**叢集內部位址**存取後端；瀏覽器不直接呼叫 gateway，也不直連內部微服務。
- API 型別只來自鎖定版本的 `contracts` codegen；不手寫 API 型別、不手改產物。
- 小團隊起步：跟隨 Next.js 官方預設路線，少引入框架外的抽象。

## 2. 技術棧總覽

| 領域 | 選擇 | 理由（摘要） |
|---|---|---|
| 執行環境 | **Node.js 24 LTS**（`.nvmrc` + `package.json#engines` 鎖定） | LTS、Next.js 官方支援 |
| 套件管理 | **pnpm**（`packageManager` 欄位鎖版本，Corepack 啟用） | 快、嚴格的依賴隔離、lockfile 穩定 |
| 語言 | **TypeScript**（`strict`、`noUncheckedIndexedAccess`） | 與 codegen 型別一路串到 UI |
| 框架 | **Next.js 16（App Router）+ React 19** | RSC 做 SSR 首屏與 SEO，Client Component 做互動；Route Handler / Server Action 即 BFF |
| API codegen | **buf + protoc-gen-es**（`@bufbuild/protobuf` v2） | 與後端同一份 proto；產生 message 型別與 service 描述 |
| RPC client | **Connect-ES v2**（`@connectrpc/connect`；server 用 `connect-node`、瀏覽器用 `connect-web`） | 後端是 Connect，同一份產物在 server / browser 都能用；走 Connect 協定（HTTP/JSON 可讀、好除錯） |
| 伺服器狀態 | **TanStack Query v5 + `@connectrpc/connect-query`** | 快取、無限捲動、樂觀更新、重試；query key 由 RPC 描述自動產生 |
| 全域狀態 | **不引入 store**（Redux / Zustand 等） | 伺服器資料交給 Query 快取、篩選與分頁放 URL、少量 UI 狀態用 React state / context |
| Design token | **`twitterlike/design-tokens`**（三平台共用）產生的 `tokens.css` | 顏色、字級、間距與 iOS／Android 同一來源；見 §3.5 |
| 樣式 | **Tailwind CSS v4**（theme 由 design token 提供） | RWD 斷點寫在 class 上，免維護 CSS 檔與命名 |
| 深色模式 | **next-themes**（`class` 策略，預設跟隨系統） | 避免首屏閃爍；與 token 的 `.dark` 選擇器對應 |
| 元件 | **shadcn/ui**（Radix primitives，程式碼複製進 repo）＋ **lucide-react** 圖示 | 無障礙行為（dialog、menu、focus）由 Radix 處理，外觀可完全自訂 |
| 表單 | **react-hook-form + zod** | 即時前端驗證；規則對齊後端限制（貼文 280 字、handle 4–15 字…），最終以後端回應為準 |
| i18n | **next-intl**（先上 `zh-TW`，結構預留 `en`） | 支援 RSC；相對時間、數字用內建 `Intl`，不另裝日期函式庫 |
| 認證 | **自建 session**：access / refresh token 存 **httpOnly cookie**，由 Next.js server 帶給 gateway | 後端已有完整 auth 服務，不用 NextAuth / Auth.js；token 不暴露給瀏覽器 JS |
| Google 登入 | **Google Identity Services**（官方 script）取得 ID token → `SignInWithGoogle` | 與後端約定一致；帶 `nonce` |
| 圖片 | `next/image`（`remotePatterns` 指向頭像來源 / 之後的媒體 CDN） | RWD 尺寸、lazy load |
| 單元／元件測試 | **Vitest + Testing Library**；API 以 Connect 的 **`createRouterTransport`** 模擬 | 不需 MSW，直接用產生的 service 型別寫假實作 |
| E2E | **Playwright**（對本機 docker compose + 後端服務；Mailpit API 取驗證碼） | 跑真的註冊 → 驗證 → 發文流程 |
| 靜態檢查 | **ESLint**（flat config + `eslint-config-next`）、**Prettier**、`tsc --noEmit` | CI 必跑 |
| 可觀測性 | Next.js `instrumentation.ts` + **OpenTelemetry**（`@vercel/otel`）→ OTel Collector；向 gateway 傳 `traceparent` | 與後端同一條 trace；前端錯誤回報（Sentry 等）待決 |
| 容器 | `output: "standalone"` → 多階段 Dockerfile → `node:24-slim`（非 root） | 映像小、不需完整 `node_modules` |
| 部署 | Kubernetes + 共用 Helm chart；ArgoCD 讀 `twitterlike/deploy`；靜態資源（`/_next/static`）前接 CDN | 與後端同一套 GitOps |
| CI | GitHub Actions | 見 §6 |

不採用：Pages Router、NextAuth / Auth.js、GraphQL、Redux、CSS-in-JS（與 RSC 不合）、直接從瀏覽器呼叫 gateway。

## 3. 架構

```
瀏覽器 ──(same-origin, httpOnly cookie)──► Next.js (web BFF) ──(Bearer, cluster 內部位址)──► gateway ──► 各服務
  │  Client Component                       │ RSC：SSR 首屏、公開頁 metadata
  │  connect-web transport                  │ /api/connect/*：Connect 轉發（cookie → Authorization）
  │  → /api/connect/*                        │ Server Action：登入、登出、註冊等設定 cookie 的操作
  └──────────────────────────────────────────┘ proxy.ts（原 middleware）：token 續期、未登入導向
```

### 3.1 兩條呼叫路徑
- **Server（RSC / Server Action）**：`lib/api/server.ts` 建立 `connect-node` transport，`baseUrl = GATEWAY_INTERNAL_URL`，從 cookie 取 access token 加上 `Authorization`。
- **Browser（Client Component）**：`connect-web` transport 指向同源 `/api/connect`。Route Handler `app/api/connect/[...path]/route.ts` 只做轉發：
  - 只接受 `POST` 與 Connect 的 content-type；檢查 `Origin` 為本站（CSRF 防護，搭配 cookie `SameSite=Lax`）。
  - 從 cookie 取 access token 加上 `Authorization`，附加 `X-Forwarded-For`、`traceparent`，轉發到 gateway 同一路徑，回應原樣串流回去。
  - **不在 web 維護 RPC 開放清單**：哪些 RPC 能對外、需什麼權限，一律由 gateway 的 policy 決定（單一事實來源）。
- 兩條路徑都用同一份 codegen 產物，元件不需知道自己在哪一端執行。

### 3.2 Session 與 token
- 登入／註冊／Google 登入／`VerifyEmail` 以 **Server Action** 呼叫 auth，成功後寫入兩個 httpOnly cookie：
  `at`（access token，`Max-Age` 15 分鐘）、`rt`（refresh token，30 天，`Path` 限縮到續期用路徑）。皆 `Secure`、`SameSite=Lax`。
- **續期集中在 `proxy.ts`**：每個頁面請求檢查 access token 剩餘時間，快過期就用 refresh token 換新並覆寫 cookie。
  `/api/connect` 收到 `unauthenticated` 時回給瀏覽器，由 client 端呼叫一次 `/api/session/refresh` 後重試。
- ⚠️ **後端 refresh token 每次使用都輪替，重用舊 token 會撤銷整個系列。** 多分頁或並行請求同時續期會把使用者登出，因此：
  - 同一個 Node process 內以 refresh token 為 key 做 **single-flight**（同時只有一個續期請求，其他等結果）；
  - 瀏覽器端以 **`navigator.locks`** 確保同一個 origin 同時只有一個分頁在續期，拿到鎖後先檢查 cookie 是否已被其他分頁更新；
  - 多副本部署時仍可能有極小機率競爭 → 見 §7（是否請後端加入短暫寬限期）。
- `GetAccount` 的結果（user ID、email 是否已驗證）在 RSC layout 取一次，經 context 提供給 client。
- 收到 `permission_denied` + `ErrorInfo.reason = "EMAIL_NOT_VERIFIED"` → 導向 `/verify-email`。註冊後 `GetMe` 回 `unavailable` 時自動重試（後端說明通常 1 秒內）。
- Gateway 的登入註冊限流以 **IP** 計：web 轉發時必須附上 `X-Forwarded-For`，且部署時 gateway 的 `TrustedProxyHops` 要把 Next.js 這一層算進去，否則所有使用者共用同一個 IP 的額度。

### 3.3 渲染策略

| 頁面 | 渲染 | 說明 |
|---|---|---|
| `/<handle>`、`/<handle>/status/<id>` | RSC SSR（動態） | 公開可讀、`generateMetadata` 輸出 OG；登入後的互動狀態（`liked`、追蹤按鈕）在 client 補 |
| `/home` | RSC 取第一頁 → client 無限捲動 | 首頁以 `HydrationBoundary` 把第一頁放進 Query 快取，之後 `useInfiniteQuery` 以游標續載 |
| `/notifications` | Client | 未讀數以 `refetchInterval`（約 30 秒、分頁不可見時暫停）輪詢；後端目前無推送通道 |
| 登入、註冊、驗證 email、忘記／重設密碼 | RSC + Server Action | 不需 client JS 也能送出 |
| 設定、封鎖／靜音清單 | Client | 需登入，無 SEO 需求 |

- 寫入操作（按讚、轉推、追蹤、刪除）用 `useMutation` **樂觀更新**，失敗時回滾並提示；成功後只 invalidate 受影響的 query。
- 互動計數以後端回應為準；不在 client 自行推算跨頁面的計數。

### 3.4 資料表示
- Proto 的 `int64`（Snowflake ID）在 protobuf-es 中是 **`bigint`**：URL、React `key`、query key 一律轉字串；不轉成 `number`（會失真）。
- 經 RSC → Client 傳遞時傳 protobuf message 物件本身（React 可序列化 bigint）；若需放進 `JSON.stringify` 的地方，使用 `toJson` / `fromJson`。
- 錯誤一律轉成 `ConnectError` 處理，依 `code` 與 `ErrorInfo.reason` 分支；`resource_exhausted` 讀 `Retry-After` 顯示倒數。

### 3.5 Design token 與樣式
- 設計值的唯一來源是 `twitterlike/design-tokens`。web 以 `design-tokens.version` 鎖定版本，`pnpm tokens` 下載對應 Release 的 `tokens.css` 到 `src/styles/tokens.css`（commit、不手改）。
- `globals.css`：`@import "tailwindcss";` 後 `@import "./tokens.css";`。tokens.css 會**清掉 Tailwind 內建色板與字級**（`--color-*: initial`、`--text-*: initial`），
  所以只能寫語意 class：`bg-background`、`text-muted-foreground`、`text-body`、`size-avatar-md`、`rounded-full`…；`bg-blue-500`、`text-sm` 不會產生。
- 間距沿用 Tailwind 數字（`p-4` = 16px），與 token 的 4px 網格一致。斷點用 Tailwind 預設值（web 專屬，不在共用 token 內）。
- 語意色名稱與 shadcn/ui 相容，shadcn 元件加入後不需改色彩變數名稱。
- 禁止寫死色碼與任意值（`bg-[#123456]`、`text-[13px]`）：ESLint 以 `eslint-plugin-tailwindcss` 或自訂規則擋下；確實需要的例外要註解原因。
- 需要新的顏色或字級時，先到 design-tokens 新增並發版，再升級 web 的版本，不在 web 自行補。
- 陰影、z-index 等 web 專屬的值定義在 `globals.css` 的 `@theme`，不放進共用 token。

## 4. 目錄結構

```
web/
├─ package.json  pnpm-lock.yaml  .nvmrc
├─ contracts.version            # 鎖定的 contract 版本，例如 contracts/v0.1.0
├─ design-tokens.version        # 鎖定的 design token 版本，例如 v0.1.0
├─ buf.gen.yaml                 # protoc-gen-es 設定
├─ scripts/codegen.sh           # 依 contracts.version 下載 GitHub Release 的 spec → buf generate
├─ scripts/tokens.sh            # 依 design-tokens.version 下載 tokens.css
├─ next.config.ts
├─ src/
│  ├─ proxy.ts                  # token 續期、未登入導向（Next 16 前稱 middleware.ts）
│  ├─ instrumentation.ts        # OpenTelemetry
│  ├─ app/
│  │  ├─ (auth)/login|signup|verify-email|forgot-password|reset-password/
│  │  ├─ (main)/home|notifications|settings/
│  │  ├─ (main)/[handle]/       # 個人頁（貼文／回覆／喜歡分頁）
│  │  ├─ (main)/[handle]/status/[id]/
│  │  └─ api/
│  │     ├─ connect/[...path]/route.ts   # Connect 轉發
│  │     └─ session/refresh/route.ts     # 續期
│  ├─ gen/                      # codegen 產物（commit 進 repo，不手改）
│  ├─ lib/
│  │  ├─ api/                   # server / browser transport、錯誤處理
│  │  └─ session/               # cookie 讀寫、single-flight 續期
│  ├─ features/                 # 依領域分：auth、tweet、timeline、profile、graph、notification
│  │  └─ tweet/                 #   components/、hooks/（query / mutation）、actions.ts
│  ├─ components/ui/            # shadcn/ui 元件
│  ├─ styles/                   # globals.css、tokens.css（design-tokens 產物，不手改）
│  └─ i18n/                     # next-intl 設定與訊息檔
├─ e2e/                         # Playwright
├─ Dockerfile
└─ docs/
   └─ tech-stack.md             # 本文件
```

規則：
- `features/A` 不 import `features/B` 的內部檔案；共用的放 `lib/` 或 `components/`。
- 只有 `lib/api/` 建立 transport；其他地方只用 hooks 或 server helper，不直接 `fetch` gateway。
- `lib/session/` 與 `GATEWAY_INTERNAL_URL` 只能在 server 端使用（`import "server-only"` 強制）。

## 5. 設定與環境

- 環境變數分兩類：
  - Server 端（執行期讀取，同一個映像可部署到各環境）：`GATEWAY_INTERNAL_URL`、`COOKIE_DOMAIN`、OTel 設定。
  - 瀏覽器端：盡量不用 `NEXT_PUBLIC_*`（會在 build 時寫死）；需要的值（如 Google client ID）由 RSC layout 讀環境變數後傳給 client。
- `.env.example` 列出所有變數；本機 `GATEWAY_INTERNAL_URL=http://localhost:8080`。

## 6. 開發流程與品質

- 本機：workspace `docker compose up -d` 起基礎設施 → 依 backend README 啟動各服務與 gateway → `pnpm dev`。
- 升級 API：改 `contracts.version` → `pnpm codegen` → 一個 PR 內修好型別錯誤。
- 升級 design token：改 `design-tokens.version` → `pnpm tokens` → 檢查畫面。
- CI 必過：`pnpm install --frozen-lockfile`、`pnpm lint`、`pnpm typecheck`、`pnpm test`、codegen 與 tokens 重新產生後無 diff、`pnpm build`、Playwright（主要流程）。
- 合併 main 後建映像推到 registry，更新 `twitterlike/deploy` 的 image tag。

## 7. 待決事項

- **後端尚未打任何 `contracts/vX.Y.Z` tag**：web 開工前需先發 `contracts/v0.1.0` 與對應 Release asset；在那之前可暫時指向 backend 的 commit。
- Refresh token 並行續期：是否請後端加入數秒的寬限期（短時間內重用剛輪替的舊 token 回傳同一組新 token），徹底避免多副本下的誤登出。
- 前端錯誤回報（Sentry 或自架）與 Web Vitals 收集。
- 通知是否改為推送（SSE / WebSocket）：需後端提供串流 RPC，目前先輪詢。
- 媒體上傳、搜尋：後端尚未實作，介面待 contract 確定後再設計。
- 無障礙標準（目標 WCAG 2.2 AA）的驗收方式（色彩對比已由 design-tokens build 檢查，其餘如鍵盤操作、螢幕閱讀器待定）。
- 品牌色與字級目前是工程先定的草案值，待設計確認（不使用 Figma，設計值直接在 design-tokens 以 PR 修改）。
