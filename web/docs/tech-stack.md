# Web 技術文件：技術棧與架構

> 狀態：草案 v0.1（2026-12）
> 範圍：`twitterlike/web`。跨 repo 協作原則見 workspace README；後端 API 與行為見 `twitterlike/backend` 的 README 與 `docs/tech-stack.md`。

## 1. 目標與限制

- 同一個 Next.js app 服務 PC 與 mobile web（RWD），不另做 m. 站。
- **混合式渲染**：
  - **公開頁面用 SSR**：個人頁（`/<handle>`）、單則貼文（`/<handle>/status/<id>`）要能被搜尋引擎與連結預覽讀到，輸出 metadata / OG 標籤。
  - **需要登入的頁面不做 SSR**（首頁 timeline、通知、設定…）：server 只送出靜態的頁面外框，資料全部在瀏覽器取得，追求即時回饋（樂觀更新、無限捲動）。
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
| 表單 | **Server Action + `useActionState` + zod**；需要即時前端驗證的複雜表單（個人檔案編輯等）再引入 react-hook-form | 規則對齊後端限制（貼文 280 字、handle 4–15 字…），最終以後端回應為準 |
| i18n | 目前只有 `zh-TW`，字串寫在元件內；要支援第二種語言時導入 **next-intl** | 相對時間、數字用內建 `Intl`，不另裝日期函式庫 |
| 認證 | **自建 session**：access / refresh token 存 **httpOnly cookie**，由 Next.js server 帶給 gateway | 後端已有完整 auth 服務，不用 NextAuth / Auth.js；token 不暴露給瀏覽器 JS |
| Google 登入 | **Google Identity Services**（官方 script）取得 ID token → Server Action 呼叫 `SignInWithGoogle` | 與後端約定一致；`nonce` 由 server 產生、存在 httpOnly cookie。client ID 執行期讀取。E2E 用假 Google（`e2e/fake-google/`） |
| 圖片 | `next/image`（`remotePatterns` 指向頭像來源 / 之後的媒體 CDN） | RWD 尺寸、lazy load |
| 單元測試 | **Vitest**（Node 環境）：session／token 續期、`/api/connect` 轉發的安全檢查、錯誤解碼、字數與 @提及位置等純邏輯 | 互動畫面由 E2E 涵蓋；需要元件測試時再加 Testing Library + jsdom，API 以 Connect 的 `createRouterTransport` 模擬（不需 MSW） |
| E2E | **Playwright**（對本機 docker compose + 後端服務；Mailpit API 取驗證碼） | 跑真的註冊 → 驗證 → 發文流程 |
| 靜態檢查 | **ESLint**（flat config + `eslint-config-next`）、**Prettier**、`tsc --noEmit` | CI 必跑 |
| 可觀測性 | Next.js `instrumentation.ts` + **OpenTelemetry**（`@vercel/otel`）→ OTLP（`OTEL_EXPORTER_OTLP_ENDPOINT`）；向 gateway 傳 `traceparent`（轉發用的 fetch 由 instrumentation 處理，server 端 Connect 呼叫由 `lib/api/tracing.ts` 的 interceptor 處理） | 後端目前尚未接 tracing，接上後即為同一條 trace；前端錯誤回報（Sentry 等）待決 |
| 容器 | `output: "standalone"` → 多階段 Dockerfile → `node:24-slim`（非 root） | 映像小、不需完整 `node_modules` |
| 部署 | Kubernetes + 共用 Helm chart；ArgoCD 讀 `twitterlike/deploy`；靜態資源（`/_next/static`）前接 CDN | 與後端同一套 GitOps |
| CI | GitHub Actions | 見 §6 |

不採用：Pages Router、NextAuth / Auth.js、GraphQL、Redux、CSS-in-JS（與 RSC 不合）、直接從瀏覽器呼叫 gateway。

## 3. 架構

```
瀏覽器 ──(same-origin, httpOnly cookie)──► Next.js (web BFF) ──(Bearer, cluster 內部位址)──► gateway ──► 各服務
  │  Client Component                       │ RSC：只有公開頁 SSR（以匿名身分呼叫，不帶使用者 token）
  │  connect-web transport                  │ /api/connect/*：Connect 轉發（cookie → Authorization）、token 續期
  │  EventSource → /api/events               │ /api/events：後端串流 RPC → Server-Sent Events（即時更新）
  │  → /api/connect/*                        │ Server Action：登入、登出、註冊等會收發 token 的操作
  └──────────────────────────────────────────┘ proxy.ts（原 middleware）：需登入頁面沒有 session cookie 時導向登入
```

### 3.1 三條呼叫路徑
- **公開頁 SSR（RSC）**：`lib/api/server.ts` 建立 `connect-node` transport，`baseUrl = GATEWAY_INTERNAL_URL`，**不帶使用者 token**（gateway 的 `Optional` 等級允許匿名）。
  好處：SSR 結果與使用者無關、可以快取；server 渲染不需處理 token 續期。
- **Server Action**：只用在會收發 token 的 auth RPC（見 §3.2），由 server 讀寫 httpOnly cookie。
- **Browser（Client Component）**：`connect-web` transport 指向同源 `/api/connect`。Route Handler `app/api/connect/[...path]/route.ts` 負責轉發：
  - 只接受 `POST` 與 Connect 的 content-type；檢查 `Origin` 為本站（CSRF 防護，搭配 cookie `SameSite=Lax`）。
  - 先讀完 request body（上限 1 MiB）再轉發：Node fetch 以串流 body 送出時，遇到 401 回應會失敗。瀏覽器只發 unary RPC，請求很小。
  - 從 cookie 取 access token 加上 `Authorization`，附加 `X-Forwarded-For`、`traceparent`（由 OpenTelemetry 產生，不照抄瀏覽器送來的），轉發到 gateway 同一路徑，回應原樣串流回去。
  - access token 過期或即將過期時先續期（見 §3.2），新的 cookie 隨這次回應一起設定。
  - **拒絕會收發 token 的 auth RPC**（`Register`、`Login`、`RefreshToken`、`Logout`、`SignInWithGoogle`、`LinkGoogle`、`VerifyEmail`、`DeleteAccount`），
    否則 token 會出現在瀏覽器 JS 拿得到的回應裡；這些只能走 Server Action。
  - 除此之外**不在 web 維護 RPC 開放清單**：哪些 RPC 能對外、需什麼權限，一律由 gateway 的 policy 決定（單一事實來源）。
- **即時更新（SSE）**：`app/api/events/route.ts`（`GET`）以使用者身分呼叫後端的串流 RPC（`WatchUnreadNotificationCount`、`WatchInbox`；
  帶 `home_since` 時加上 `WatchHomeTimeline`），轉成 `text/event-stream`（`event: unread`、`event: inbox`、`event: home`），每 20 秒送註解心跳。
  私訊串流失敗時只送 `event: inbox-closed`（客戶端改用輪詢），不中斷其他即時更新。
  - CSRF：EventSource 的同源 GET 不一定帶 `Origin`，以 `Sec-Fetch-Site: same-origin` 判斷。未登入回 401；第一則訊息前上游失敗時回 401／503（瀏覽器不會快速重連）。
  - 後端約 4 分鐘後正常結束串流，回應隨之結束，EventSource 自動重連（`retry: 1000`），重連時順便續期 access token。
  - 瀏覽器端 `features/realtime/realtime.ts`：每個分頁一條 EventSource，由需要的元件共用；連不上時（401／503）退回輪詢，並以 5–60 秒退避重試。
  - 未讀數：連線中用串流的值，否則每分鐘輪詢。首頁：「顯示 N 則新貼文」按鈕，點了回到頂端並從第一頁重新載入；目前最新一則改變時以新的 `home_since` 重新連線。
  - 私訊：`inbox` 的最新訊息 ID 或對方已讀版本改變時，私訊頁重新取得對話列表與目前的對話（`features/messages/inbox.ts`）；串流不可用時列表每 15 秒、對話每 10 秒輪詢。
  - 限制：開發環境（HTTP/1.1）每個網域最多 6 條連線，每個分頁佔一條；開很多分頁時會卡住其他請求。正式環境經 HTTP/2 不受此限。
- 三條路徑都用同一份 codegen 產物。

### 3.2 Session 與 token
- 登入／註冊／Google 登入／`VerifyEmail`／`LinkGoogle` 以 **Server Action** 呼叫 auth，成功後寫入 cookie：
  `at`（access token，15 分鐘）、`rt`（refresh token，30 天），皆 `HttpOnly`、`SameSite=Lax`，正式環境加 `Secure`；
  另有不含秘密、JS 可讀的 `signed_in=1`，讓公開頁知道「可能已登入」而去取目前使用者。登出與刪除帳號也走 Server Action，結束後清除 cookie。
- 改變身分的 Server Action（登入、註冊、驗證 email）成功時不在 server 端 redirect，而是回傳目的地：client 先清除查詢快取再導向，
  避免顯示上一個身分（或匿名時）的快取資料。登出後整頁重新載入。
- **續期只在 `/api/connect` 做**：需登入的頁面不做 SSR，server 渲染時從不以使用者身分呼叫後端，所以只有瀏覽器發出的 API 請求需要有效的 access token。
  轉發前若 `at` 不存在或剩不到 1 分鐘、且有 `rt`，先換發再轉發，並在回應中設定新 cookie。
- ⚠️ **後端 refresh token 每次使用都輪替，重用舊 token 會撤銷整個系列。** 同一個瀏覽器的並行請求（含多分頁）會同時帶著舊的 `rt` 進來，因此：
  - 同一個 Node process 內以 refresh token 為 key 做 **single-flight**：同時只送一次 `RefreshToken`，其他請求等同一個結果、設定同一組 cookie；結果保留 10 秒，給稍晚才到、仍帶舊 `rt` 的請求使用。
    （已驗證：5 個並行請求只換發一次，新的 `rt` 可繼續使用。）
  - 多副本部署時，同一使用者的請求可能落在不同副本而重複續期 → 見 §7（請後端加入短暫寬限期，或 ingress 以 session 做 sticky）。
- 續期失敗（`rt` 無效、已撤銷）→ 清除 cookie、以匿名身分繼續轉發；需登入的 RPC 回 `unauthenticated`，client 導向 `/login?next=<目前頁面>`。
- **`proxy.ts` 只做便宜的檢查**：需登入的路由沒有 `rt` cookie 就導向登入頁；已登入時進入 `/`、`/login`、`/signup` 導向 `/home`。不呼叫後端；token 是否真的有效由之後的 API 請求決定。
- 目前使用者：client 端以 `useQuery(GetAccount)`、`useQuery(GetMe)` 取得，經 context 提供。需登入區取得前顯示骨架；公開頁只有 `signed_in` 時才查詢。
- 收到 `permission_denied` + `ErrorInfo.reason = "EMAIL_NOT_VERIFIED"` → 導向 `/verify-email`。註冊後 `GetMe` 回 `unavailable` 時自動重試（後端說明通常 1 秒內）。
- Gateway 的登入註冊限流以 **IP** 計：web 轉發時必須附上 `X-Forwarded-For`，且部署時 gateway 的 `TrustedProxyHops` 要把 Next.js 這一層算進去，否則所有使用者共用同一個 IP 的額度。

### 3.3 渲染策略

| 頁面 | 渲染 | 說明 |
|---|---|---|
| `/<handle>`、`/<handle>/status/<id>` | **SSR**（匿名） | 公開可讀、`generateMetadata` 輸出 OG。SSR 資料作為 Query 的 initialData；確認登入身分後在 client 以自己的身分重新取得，補上 `liked`、`retweeted`、追蹤按鈕等個人狀態 |
| `/<handle>/followers`、`/following`、`/status/<id>/likes`、`/retweets` | 外框 SSR、清單 **CSR** | 清單變動頻繁、不需收錄（`noindex`）；只回傳 ID，每頁再 `BatchGetProfiles` |
| 登入、註冊、忘記／重設密碼 | 靜態頁 + Server Action | 公開頁面，不需資料；表單送出走 Server Action |
| `/home` | **CSR** | `useInfiniteQuery` 以游標分頁、無限捲動 |
| `/notifications` | **CSR** | 未讀數以 `refetchInterval`（每分鐘、分頁不可見時暫停，切回分頁時立即更新）輪詢；進入通知頁即標示為已讀；後端目前無推送通道 |
| `/verify-email`、設定、封鎖／靜音清單 | **CSR** | 需登入，無 SEO 需求 |

- 公開頁的 server HTML 一律是未登入的樣子。`useOptionalCurrentUser()` 在 hydrate 期間回傳 null、之後才是目前使用者，
  否則 Suspense 內較晚 hydrate 的區塊會與 server HTML 不符（React #418）。E2E 遇到頁面未捕捉的錯誤一律失敗（`e2e/test.ts`）。
- Next.js 16 預設啟用 **Cache Components**（`cacheComponents: true`）：
  - 需登入的頁面放在 route group `(app)`，build 時預先產生靜態外框（導覽列、骨架），資料全部在瀏覽器取得。
  - 公開頁放在 `(public)`：外框預先產生，資料在 `<Suspense>` 內串流；資料函式以 `"use cache"` + `cacheLife("seconds")` 快取（匿名取得，與觀看者無關）。
  - 讀取請求期資料（`params`、`searchParams`、`usePathname()` 等）的元件必須放在 `<Suspense>` 內，否則 build 失敗。
- `/home`、`/login` 等固定路徑優先於 `/[handle]`。新增頂層路徑時：名稱含 `-`（handle 不允許）就不會與 handle 衝突；否則要先加入後端 user 服務的 handle 保留字（`services/user/internal/service/handle.go`）。

- 寫入操作（按讚、轉推、追蹤、刪除）用 `useMutation` **樂觀更新**，失敗時回滾並提示；成功後只 invalidate 受影響的 query。
- 互動計數以後端回應為準；不在 client 自行推算跨頁面的計數。

### 3.4 資料表示
- Proto 的 `int64`（Snowflake ID）在 protobuf-es 中是 **`bigint`**：URL、React `key`、query key 一律轉字串；不轉成 `number`（會失真）。
- 公開頁 SSR → Client 傳遞時傳 protobuf message 物件本身（React 可序列化 bigint）；若需放進 `JSON.stringify` 的地方，使用 `toJson` / `fromJson`。
- 貼文字數與 `@提及` 的位置以 **Unicode code point** 計算（後端 Go 的 rune），JS 端用 `Array.from(text)`，不可用 `text.length`／`slice`（UTF-16，emoji 會錯位）。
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
├─ package.json  pnpm-lock.yaml  .nvmrc  .env.example
├─ contracts.version            # 鎖定的 contract 版本，例如 contracts/v0.1.0
├─ design-tokens.version        # 鎖定的 design token 版本，例如 v0.1.1
├─ buf.gen.yaml                 # protoc-gen-es 設定
├─ scripts/codegen.sh           # 依 contracts.version 產生 src/gen/（目前讀本機 backend repo 的 tag）
├─ scripts/tokens.sh            # 依 design-tokens.version 更新 tokens.css（目前讀本機 design-tokens repo 的 tag）
├─ next.config.ts  playwright.config.ts
├─ AGENTS.md                    # Next.js 產生的 AI agent 說明（next dev 會自動維護）
├─ src/
│  ├─ proxy.ts                  # 未登入導向登入頁、已登入離開登入頁（Next 16 前稱 middleware.ts）
│  ├─ instrumentation.ts        # OpenTelemetry（@vercel/otel）
│  ├─ app/
│  │  ├─ layout.tsx  providers.tsx  globals.css
│  │  ├─ (auth)/login|signup/   # 靜態頁 + Server Action
│  │  ├─ (app)/home|notifications|verify-email/   # 需登入、CSR（之後：settings）
│  │  ├─ (public)/[handle]/     # 個人頁，SSR
│  │  ├─ (public)/[handle]/status/[id]/   # 單則貼文（討論串、回覆），SSR
│  │  └─ api/connect/[...path]/route.ts   # Connect 轉發 + token 續期
│  ├─ gen/                      # codegen 產物（commit 進 repo，不手改）
│  ├─ lib/
│  │  ├─ api/                   # server / browser transport、錯誤處理
│  │  └─ session/               # cookie 讀寫、single-flight 續期、auth Server Actions
│  ├─ features/                 # 依領域分：auth、session、shell、timeline、tweet、profile、status、notifications
│  ├─ components/               # 與領域無關的元件（load-more…）
│  │  └─ ui/                    # 基礎元件（shadcn/ui 風格）
│  └─ styles/tokens.css         # design-tokens 產物，不手改
├─ e2e/                         # Playwright
├─ Dockerfile                   # standalone + distroless（見 README）
└─ docs/
   └─ tech-stack.md             # 本文件
```

規則：
- 跨 feature 只 import 對方對外的元件與 hook（例如 `tweet/tweet-card`、`timeline/composer`、`session/current-user`），不 import 對方的資料取得（`data.ts`）或內部 helper；與領域無關的放 `lib/` 或 `components/`。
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
- E2E（`pnpm e2e`）對真的後端跑，gateway 以 `RATE_LIMIT_ENABLED=false` 啟動（測試都從同一個 IP 註冊登入，會碰到每分鐘 10 次的限制）。
  驗證碼從 Mailpit API 取得。WSL／Linux 第一次執行前需 `sudo pnpm exec playwright install-deps chromium` 安裝瀏覽器的系統套件。
- CI 必過：`pnpm install --frozen-lockfile`、`pnpm check`（Prettier、ESLint、tsc、Vitest）、codegen 與 tokens 重新產生後無 diff、`pnpm build`、`pnpm e2e`。
- 合併 main 後建映像推到 registry，更新 `twitterlike/deploy` 的 image tag。

## 7. 待決事項

- **後端尚未打任何 `contracts/vX.Y.Z` tag**：web 開工前需先發 `contracts/v0.1.0` 與對應 Release asset；在那之前可暫時指向 backend 的 commit。
- Refresh token 並行續期：是否請後端加入數秒的寬限期（短時間內重用剛輪替的舊 token 回傳同一組新 token），徹底避免多副本下的誤登出。
- 前端錯誤回報（Sentry 或自架）與 Web Vitals 收集。
- 搜尋：後端尚未實作，介面待 contract 確定後再設計。貼文附圖待後端 media 支援（目前只有頭像，見 README「頭像上傳」）。
- 頭像改用 `next/image`：待正式環境的媒體 CDN 網域確定後設定 `remotePatterns`（目前頭像來源有 Google 與本機 MinIO，先用 `<img>`）。
- 無障礙標準（目標 WCAG 2.2 AA）的驗收方式（色彩對比已由 design-tokens build 檢查，其餘如鍵盤操作、螢幕閱讀器待定）。
- 品牌色與字級目前是工程先定的草案值，待設計確認（不使用 Figma，設計值直接在 design-tokens 以 PR 修改）。
