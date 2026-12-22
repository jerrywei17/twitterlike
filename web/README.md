# twitterlike/web

Next.js（SSR + CSR 混合），PC 與 mobile web 共用同一個 app（RWD）。整體架構見 workspace repo（`twitterlike/workspace`）的 README；技術選擇與架構見 [docs/tech-stack.md](docs/tech-stack.md)。

- Next.js server 端即 web BFF，只經由 gateway 的叢集內部位址存取後端
- 公開頁（個人頁）SSR；需要登入的頁面只在瀏覽器渲染
- API client 由鎖定版本的 `contracts`（monorepo 的 `contracts/vX.Y.Z` tag）codegen 產生，產物 commit 進 repo，不手改；設計值來自 `design-tokens`

## 開發

```bash
# workspace 根目錄：基礎設施
docker compose up -d
# backend/：依 backend README 啟動各服務與 gateway（make run-auth、run-user… run-media、run-gateway）

cp .env.example .env.local   # GATEWAY_INTERNAL_URL、GOOGLE_CLIENT_ID（選填）
pnpm install
pnpm dev                     # http://localhost:3000
```

| 指令 | 用途 |
|---|---|
| `pnpm codegen` | 依 `contracts.version` 重新產生 `src/gen/` |
| `pnpm tokens` | 依 `design-tokens.version` 更新 `src/styles/tokens.css` |
| `pnpm test` | Vitest 單元測試（不需後端） |
| `pnpm check` | Prettier、ESLint、型別檢查、單元測試 |
| `pnpm build` | production build |
| `pnpm e2e` | Playwright E2E（需後端在跑，gateway 以 `RATE_LIMIT_ENABLED=false` 啟動；見 docs §6） |

### 頭像上傳

設定頁選檔後依序呼叫 `MediaService.CreateUpload` → 瀏覽器直接以 multipart POST 上傳到物件儲存（不經過 Next.js 與 gateway）→
`CompleteUpload`（後端裁成正方形 400×400）→ `UserService.SetAvatar`。web 不需要額外設定；本機物件儲存是 workspace compose 的 MinIO（:9000），
backend 需啟動 `make run-media`。頭像網址由後端的 `MEDIA_PUBLIC_BASE_URL` 決定，目前以 `<img>` 顯示。

### 貼文圖片

發文框可加入最多 4 張圖片（`TWEET_IMAGE`，流程同頭像，選檔後立即上傳，`src/features/media/use-image-upload.ts`），
全部上傳完成才能發文；有圖片時文字可留空。每張可加替代文字（`alt`，≤ 1000 字）。
貼文中 1 張依原比例顯示，2–4 張排成 16:9 格子，點圖片以對話框檢視大圖（左右鍵切換）。單則貼文頁的 OG 圖片用貼文的圖片。

### 影片與 GIF

同一個按鈕也可選影片（MP4／MOV／WebM／MKV，≤ 100 MB、≤ 140 秒，`TWEET_VIDEO`）或 GIF 檔（≤ 15 MB、≤ 60 秒，`TWEET_GIF`，一律當成動畫）。
一則只能附加 1 個影片或 GIF，且不能和圖片一起（`src/features/tweet/attachments.tsx`）。
上傳後服務端在背景轉檔，`useMediaUpload` 每 1.5 秒再呼叫 `CompleteUpload` 直到完成（最多等 12 分鐘），期間預覽顯示「處理中」；
失敗時依服務端的原因代碼（太長、太大、不支援）顯示訊息。
貼文中影片以原生控制播放（`preload=metadata`、顯示封面）；GIF 無聲循環自動播放，角落按鈕可暫停，系統要求減少動態效果時預設暫停（`src/features/tweet/video-media.tsx`）。
E2E 的測試檔在 `e2e/fixtures/`；Playwright 內建的 Chromium 不能解碼 H.264，所以只驗證元素與檔案，不驗證播放。

### 搜尋

`/search?q=…`（使用者分頁加 `&f=users`）：導覽列的「搜尋」進入，未登入也可使用。貼文用 `TweetService.SearchTweets`
（每個以空白分隔的詞都要出現，最新在前），使用者用 `UserService.SearchUsers`（handle 或顯示名稱，可帶 @）。
結果只在瀏覽器取得、不給搜尋引擎收錄（`src/features/search/`）。
還沒輸入時顯示最近 24 小時的熱門標籤（`TweetService.ListTrendingHashtags`，後端快取約 1 分鐘）。
貼文中的 #標籤（`Tweet.hashtags`）連到 `/search?q=%23標籤`，後端以標籤完全相符搜尋（不分大小寫）。

### 引用轉推

轉推按鈕是選單：「轉推／取消轉推」與「引用」。引用在對話框中的發文框撰寫（`CreateTweet` 帶 `quote_tweet_id`），
發佈後在對話框中提供「查看」連結，在首頁時也直接放到最上方。貼文中嵌入被引用的貼文（`src/features/tweet/quoted-tweet.tsx`），
原文已刪除或有封鎖關係時顯示「無法顯示這則貼文」。單則貼文頁顯示引用數，連到 `/…/status/[id]/quotes`（與喜歡、轉推同一組分頁）。

### Google 登入

`GOOGLE_CLIENT_ID`（Web 的 OAuth client ID）在執行期讀取，未設定時不顯示 Google 登入。auth 服務的 `GOOGLE_CLIENT_IDS` 必須包含同一個 ID。
瀏覽器以 Google Identity Services 取得 ID token，由 Server Action 呼叫 `SignInWithGoogle`／`LinkGoogle`；nonce 由 server 產生並存在 httpOnly cookie。

E2E 不連真的 Google：`e2e/fake-google/server.mjs`（port 9876，Playwright 會自動啟動）簽發 ID token 並提供假的 GIS script。要跑 Google 測試：

```bash
# auth 服務
GOOGLE_CLIENT_IDS=e2e-web.apps.googleusercontent.com GOOGLE_JWKS_URL=http://localhost:9876/certs make run-auth
# web
GOOGLE_CLIENT_ID=e2e-web.apps.googleusercontent.com pnpm start
```

未設定、或設定的是真的 client ID（本機手動測試 Google 登入）時，`e2e/google.spec.ts` 會自動跳過。

## 容器映像

```bash
docker build -t twitterlike/web:dev .
docker run -p 3000:3000 -e GATEWAY_INTERNAL_URL=http://<gateway>:8080 twitterlike/web:dev
```

- Next.js `output: "standalone"`，執行於 distroless（nonroot，無 shell）。映像約 180 MB。
- 設定全部在執行期以環境變數提供：`GATEWAY_INTERNAL_URL`、`GOOGLE_CLIENT_ID`（選填）、OpenTelemetry 的標準 `OTEL_*`（選填）。同一個映像部署到各環境。
- 存活檢查：`GET /api/healthz`（不呼叫 gateway）。
- 經 ingress 時須保留 `Host` 或設定 `X-Forwarded-Host`：`/api/connect` 以它比對請求的 `Origin`（防 CSRF）。
- WSL + Docker Desktop 本機測試時，容器連不到 WSL 的 `localhost`，`GATEWAY_INTERNAL_URL` 請用 WSL 的 IP（`hostname -I`）。

## 追蹤（OpenTelemetry）

設定 `OTEL_EXPORTER_OTLP_ENDPOINT` 即匯出 trace（未設定時不匯出）；其他用標準的 `OTEL_SERVICE_NAME`（預設 `web`）、`OTEL_TRACES_SAMPLER`／`OTEL_TRACES_SAMPLER_ARG`、`OTEL_SDK_DISABLED`。
對 gateway 的請求帶 W3C `traceparent`；gateway 以 `TRACING_TRUST_INCOMING=true` 啟動時（本機 `make run-gateway` 預設開啟）會沿用它，前後端即為同一條 trace。本機查看：

```bash
docker compose --profile tracing up -d jaeger                  # 在 workspace 根目錄；後端以 make run-<服務> TRACING=1 啟動
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 pnpm start   # UI：http://localhost:16686
```
