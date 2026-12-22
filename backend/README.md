# backend

類 Twitter 服務的後端：Go 微服務 monorepo，API 以 Protobuf 定義、以 Connect 提供，客戶端（web、iOS、Android）一律經由 gateway 存取。
整體架構與跨 repo 協作原則見 workspace repo 的 README；各項技術選擇的理由見 [docs/tech-stack.md](docs/tech-stack.md)。

## 功能

| 領域 | 功能 |
|---|---|
| 帳號 | email + 密碼註冊登入、Google 登入（含帳號合併／綁定）、access token + 可撤銷的 refresh token、登出、刪除帳號（再次確認身分，各服務清除資料） |
| Email | 6 位數驗證碼驗證 email；未驗證帳號只能讀、7 天未驗證自動刪除；忘記密碼（重設連結） |
| 個人檔案 | handle（可改，不分大小寫唯一、保留字）、顯示名稱、自我介紹、所在地、個人網站、頭像（上傳或來自 Google）、封面圖；以 ID 或 handle 查詢、批次查詢；個人頁「媒體」分頁 |
| 媒體 | 頭像與貼文圖片上傳：客戶端以 presigned POST 直傳物件儲存，服務解碼、依 EXIF 轉正、重新編碼為 JPEG（去除 metadata）；頭像裁成 400×400，封面裁成 1500×500，貼文圖片保持比例、長邊 ≤ 2048；影片與 GIF 動畫以 ffmpeg 在背景轉成 H.264 MP4 並產生封面 |
| 追蹤 | 追蹤／取消追蹤、追蹤者與追蹤中清單（分頁）、追蹤數、與多位使用者的關係（追蹤按鈕狀態）；每人最多追蹤 5,000 人；推薦追蹤 |
| 貼文 | 發文（280 字、最多 4 張圖片或 1 支影片／1 個 GIF，含替代文字）、回覆（多層討論串、回覆數）、@提及、#標籤、投票（2–4 個選項、5 分鐘到 7 天）、編輯（30 分鐘內、最多 5 次，保留編輯紀錄）、刪除、個人頁面貼文列表（貼文／含回覆）、某則貼文的回覆列表 |
| 互動 | 按讚／取消、轉推／取消、引用轉推（按讚數、轉推數、引用數、「我是否已按讚／轉推」）、個人頁面「喜歡」分頁、按讚者與轉推者列表、引用這則貼文的貼文列表 |
| 通知 | 追蹤、按讚、轉推、引用、回覆、@提及通知；取消行為或刪除貼文時撤回；未讀數（含即時更新串流）、標示已讀 |
| 私訊 | 一對一對話（追蹤你的人、或曾傳訊息給你的人才能傳給你；有封鎖關係時不行）、對話列表與未讀對話數、已讀狀態（含對方已讀）、收件匣即時更新串流 |
| 列表 | 自訂列表（公開或私人、每人 20 個、每個 100 人）、列表的 timeline、加入／移除成員、某人的列表 |
| 私人帳號 | 保護貼文（追蹤需要核准；只有本人與追蹤者看得到貼文、喜歡、追蹤者與追蹤中清單；不能被轉推或引用）、追蹤請求（核准／拒絕／取消；改回公開時全部核准） |
| 封鎖／靜音 | 封鎖（解除雙方追蹤，雙方不能互相追蹤與互動、互相看不到貼文與通知）、靜音（對方不知道；首頁與通知不再出現他）、封鎖與靜音清單 |
| 搜尋 | 搜尋使用者（handle、顯示名稱，相符程度排序）、搜尋貼文（包含所有關鍵字，最新在前；中文可用；`#標籤` 完全相符）、最近 24 小時的熱門標籤 |
| 首頁 timeline | 追蹤對象與自己的貼文，最新在前、游標分頁；混合式 fan-out（一般帳號推送、大帳號讀取時合併）；Redis 遺失資料時自動重建；新貼文數的即時更新串流 |
| 平台 | 單一對外入口 gateway：JWT 驗證、per-RPC 開放清單、Redis 限流、CORS；服務間以 Kafka 事件同步資料 |

尚未實作：推播（APNs／FCM）、Apple 登入、mobile-bff。

## 技術棧

| 領域 | 選擇 |
|---|---|
| 語言 | Go（版本見 `go.mod`），單一 Go module |
| API | Protobuf + [buf](https://buf.build)（lint、breaking 檢查、產生程式碼），[Connect](https://connectrpc.com)（同時支援 gRPC、gRPC-Web、HTTP/JSON） |
| 資料庫 | PostgreSQL 17；pgx/v5、[sqlc](https://sqlc.dev)（SQL 產生型別安全的 Go）、[goose](https://github.com/pressly/goose)（migration，嵌入 binary） |
| 快取／限流 | Redis 7（go-redis/v9）：首頁 timeline、gateway 限流 |
| 事件 | Kafka（franz-go）；Transactional Outbox 發送、消費端以事件 ID 去重 |
| 物件儲存 | S3 相容（本機 MinIO；minio-go）；圖片處理用標準庫與 `golang.org/x/image` |
| 認證 | 自建 auth：EdDSA（Ed25519）JWT access token + JWKS、輪替式 refresh token、argon2id 密碼雜湊；Google ID token 驗證（go-oidc） |
| ID | Snowflake 式 64-bit ID（時間可排序，用於分頁游標） |
| 寄信 | SMTP（本機用 Mailpit） |
| 設定／日誌 | 環境變數（caarlos0/env）、`log/slog`（有 trace 時附上 `trace_id`、`span_id`） |
| Tracing | OpenTelemetry，OTLP/HTTP 匯出；Connect 用 otelconnect、Postgres 用 otelpgx、Redis 用 redisotel；Kafka 事件經 outbox 傳遞 trace context |
| 測試 | `testing` + go-cmp；testcontainers-go 對真的 Postgres、Redis、Kafka 做整合測試 |
| 品質 | golangci-lint、govulncheck、`buf lint`、`buf breaking`、產生的程式碼不得與 commit 不同（CI 檢查） |
| 部署 | 共用多階段 Dockerfile → distroless 映像；之後 Kubernetes + Helm + ArgoCD（`twitterlike/deploy`） |

## 架構

```
web / mobile-bff ──► gateway :8080 ──► auth :8082 ──┐
      │                │ JWT 驗證、限流   user :8083   │ Postgres（每服務一個 database）
      │                │                  graph :8084  │
      │                │                  tweet :8081 ─┤
      │                ├────────────────► notification :8087
      │                ├────────────────► media :8088 ──► S3（MinIO）
      │                ├────────────────► dm :8089 ──► graph、user（傳送時檢查）、media（私訊圖片）
      │                ├────────────────► moderation :8090 ──► tweet（移除貼文）、dm（檢舉私訊）、auth（停權）
      │                └────────────────► timeline :8085 ──► Redis ◄── fanout（worker）
      │                                         │ hydrate：tweet、user、graph
      └── 上傳檔案（presigned POST）直接到 S3
            auth / graph / tweet / dm ── outbox ──► Kafka ──► user、graph、tweet、fanout、notification、media、dm、moderation
```

| 服務 | 職責 | 資料 | 發出事件 | 消費事件 |
|---|---|---|---|---|
| `gateway` | 對外唯一入口：驗證 JWT、轉發開放的 RPC、限流、CORS | Redis（限流） | — | — |
| `auth` | 帳號、密碼、Google 登入、token、email 驗證、忘記密碼、管理者（`authctl`）與停權 | Postgres `auth` | `UserRegistered`、`UserDeleted`、`AccountSuspended`、`AccountUnsuspended` | — |
| `user` | 公開個人檔案與 handle | Postgres `user` | — | auth、graph（受保護的標記） |
| `graph` | 追蹤關係與追蹤數、封鎖、靜音、私人帳號與追蹤請求、列表（`ListService`） | Postgres `graph` | `UserFollowed`、`UserUnfollowed`、`UserBlocked`、`UserUnblocked`、`UserMuted`、`UserUnmuted`、`UserProtectionChanged` | auth |
| `tweet` | 貼文、回覆、@提及、圖片、轉推、按讚、書籤、釘選、刪除、各種列表 | Postgres `tweet` | `TweetCreated`、`TweetEdited`、`TweetDeleted`、`TweetLiked`、`TweetUnliked` | auth（刪除帳號的資料）、graph（封鎖） |
| `notification` | 通知產生、列表、已讀狀態 | Postgres `notification` | — | auth、graph、tweet |
| `dm` | 私訊（一對一與群組）：對話、訊息、圖片、已讀狀態 | Postgres `dm` | `DirectMessageSent`、`DirectMessageUnsent`、`DirectMessageGroupDeleted` | auth（刪除帳號、停權）、graph（靜音） |
| `moderation` | 檢舉貼文、帳號、私訊（合併成案件）與管理後台：移除貼文、停權 | Postgres `moderation` | — | auth（刪除帳號） |
| `media` | 上傳（presigned POST）、圖片處理、公開網址與私訊圖片的簽章網址 | Postgres `media`、S3 | — | auth、tweet（貼文圖片的使用與刪除）、user（換掉的頭像、封面）、dm（私訊圖片的使用與收回） |
| `timeline` | 首頁與列表 timeline 讀取（合併、重建、hydrate） | Redis | — | — |
| `fanout` | 把貼文推入追蹤者的首頁（與 timeline 同目錄，獨立部署） | Redis | — | tweet、graph、auth |
| `testboard` | 開發工具，不是產品功能：記錄 API 回歸測試（`apitest/`）的結果，網頁顯示每個功能的完整 trace（見下方「API 回歸測試」） | Postgres `testboard` | — | — |

原則：每個服務只讀寫自己的資料，需要別人的資料就透過 RPC 或事件；服務間呼叫走內部網路的 Connect（gRPC），使用者身分由 gateway 以 `X-Twitterlike-User-Id` 往下傳。

Tracing：W3C `traceparent` 隨 Connect 呼叫往下傳；發出事件時，trace context 與事件一起寫進 outbox（`trace_context` 欄位），relay 送出時以 producer span 接續並放進 Kafka header，消費端再以 consumer span 接續，因此一個請求引發的非同步處理也在同一條 trace 上。gateway 是信任邊界：`TRACING_TRUST_INCOMING=true` 時沿用呼叫端帶來的 trace（本機、test 環境的 API 回歸測試），否則移除外部的 trace header，由 gateway 開始新的 trace。沒有上游的 client／producer span 不會開始新的 trace，背景工作（relay 輪詢、排程）因此不會產生零散的 trace。

## 目錄結構

```
contracts/twitterlike/<service>/v1/   # API 唯一定義來源（Protobuf）；合併後打 tag contracts/vX.Y.Z
contracts/twitterlike/events/v1/      # Kafka 事件
gen/                                  # buf 產生的程式碼（commit 進 repo，勿手改）
services/<service>/
  cmd/<binary>/main.go                # 組裝依賴、啟動（一個服務可有多個執行檔，如 timeline/cmd/fanout）
  internal/handler|service|store|...  # API 層、業務邏輯、sqlc 產生的查詢
  queries/*.sql  migrations/*.sql     # sqlc 輸入、goose migration
libs/                                 # 只放基礎設施，不放業務邏輯（下表）
apitest/                              # API 回歸測試（build tag apitest）；apitest/harness 是測試框架
deploy/Dockerfile                     # 所有服務共用（--build-arg SERVICE=<服務> [CMD=<執行檔>]）
docs/tech-stack.md                    # 技術選擇與理由
```

| lib | 用途 |
|---|---|
| `config`、`observability` | 環境變數設定、slog logger、OpenTelemetry tracing（`SetupTracing`、`RPCInterceptor`、取樣規則） |
| `server` | h2c HTTP server、`/healthz`、`/readyz`、graceful shutdown |
| `authctx`、`jwtauth` | 使用者身分在服務間傳遞；JWT 驗證（JWKS 快取） |
| `pgxutil`、`redisx`、`kafkax`、`rpcclient` | Postgres 連線／交易／migration、Redis、Kafka（含 trace header carrier）、服務間 Connect client（`rpcclient.GRPC()`：gRPC + tracing） |
| `outbox`、`inbox`、`consumer` | 事件發送（outbox + relay）、去重、Kafka consumer group |
| `idgen`、`pagetoken` | Snowflake ID、分頁 token |
| `tombstone` | 已刪除使用者的墓碑：拒絕刪除後（舊 token）的寫入，且與資料清除互斥 |
| `testutil/{pgtest,redistest,kafkatest}` | 整合測試用的一次性容器 |
| `testutil/oteltest` | 在測試中記錄 span（共用的 recorder，依 trace ID 篩選） |

## 本機開發

需要：Go（版本見 `go.mod`）、[buf](https://buf.build)、Docker。sqlc 與 protoc 外掛以 `go.mod` 的 `tool` 鎖定版本，不需另外安裝。

```bash
# 在 workspace 根目錄起基礎設施（Postgres、Redis、Kafka、MinIO、Mailpit；信件可在 http://localhost:8025 查看）
docker compose up -d

# 在 backend/
make db-create      # 為每個有資料庫的服務建立獨立 database
make run-auth       # :8082（開發用 JWT 金鑰在 Makefile；寄信到 Mailpit）
make run-user       # :8083
make run-graph      # :8084
make run-tweet      # :8081
make run-timeline   # :8085
make run-fanout     # 健康檢查 :8086
make run-notification # :8087
make run-dm           # :8089
make run-moderation   # :8090
make authctl ARGS="admin grant you@example.com"  # 指定管理者（重新登入或換發 token 後生效）
make run-media      # :8088（需要 MinIO；啟動時建立 bucket `media`，`avatars/`、`banners/`、`images/`、`videos/` 可公開讀取，`dm/` 不公開）
make run-gateway    # :8080（對外入口；需先啟動上面的服務）

# 查看 trace（選用）：以 TRACING=1 啟動各服務，span 送到 testboard（:8091），testboard 再轉送給 Jaeger
make run-testboard         # :8091
make run-tweet TRACING=1   # 其他 run-* 相同；未設定時不輸出 span，但仍會傳遞 traceparent
docker compose --profile tracing up -d jaeger   # 選用，在 workspace 根目錄；UI 在 http://localhost:16686
# 只用 Jaeger、不跑 testboard：make run-tweet TRACING=1 OTEL_ENDPOINT=http://localhost:4318

# API 回歸測試（見下方「API 回歸測試」）
make run-gateway TRACING=1 GATEWAY_RATE_LIMIT=false   # 測試會建立很多使用者，gateway 關閉限流
make apitest               # 全部功能；結果在 http://localhost:8091
make apitest RUN=TestPost  # 只跑名稱符合的功能

make generate       # 改了 .proto 或 queries/*.sql 後重新產生
make test           # 含 testcontainers 整合測試（需要 Docker）
make test-short     # 只跑不需 Docker 的測試
make docker         # 每個執行檔建一個映像 twitterlike/<執行檔>:dev
```

呼叫 API（經 gateway；Connect 支援 HTTP/JSON，int64 在 JSON 中是字串）：

```bash
curl -XPOST localhost:8080/twitterlike.auth.v1.AuthService/Register \
  -H 'Content-Type: application/json' -d '{"email":"alice@example.com","password":"correct horse"}'

curl -XPOST localhost:8080/twitterlike.tweet.v1.TweetService/CreateTweet \
  -H 'Content-Type: application/json' -H "Authorization: Bearer $ACCESS_TOKEN" -d '{"text":"hello"}'

curl -XPOST localhost:8080/twitterlike.timeline.v1.TimelineService/GetHomeTimeline \
  -H 'Content-Type: application/json' -H "Authorization: Bearer $ACCESS_TOKEN" -d '{}'
```

除錯時可直接打內部服務，以 `X-Twitterlike-User-Id: <id>` 代替 token（正式環境由 gateway 驗證 JWT 後填入，外部帶入的會被移除）。

## 開發規則

- **contracts 只新增、不破壞**：不改型別、不重用欄位編號（`buf breaking` 檢查）。跨 repo 順序：contracts → 後端實作 → 客戶端更新 contract 版本並重新 codegen。
- **不手改產生的程式碼**（`gen/`、`internal/store/`）；改 `.proto` 或 SQL 後 `make generate`，CI 會檢查產物是否一致。
- **新增對外 RPC 要在 gateway 開放清單加一行**（`services/gateway/internal/policy`），並選擇存取等級：
  `Public`（不需登入）、`Optional`、`Required`（需登入）、`Verified`（需登入且 email 已驗證；所有寫入都用這個，`policy_test` 會檢查）。
  只給內部服務用的 RPC 不放進清單，並加進 `TestInternalOnlyNotExposed`。
- **事件消費必須冪等**：在業務交易中以 `outbox.Enqueue` 發事件；消費端用 `inbox.Process` 去重，或確保操作本身冪等。
- **會寫入使用者資料的服務要處理 `UserDeleted`**：清除該使用者的資料，並以 `libs/tombstone` 拒絕其後續寫入（見下方「刪除帳號」）。
- `libs/` 只放基礎設施；服務之間不共用資料庫。

## 各服務細節

### Gateway
- 只轉發開放清單上的 RPC，其餘回 `not_found`。
- 驗證 `Authorization: Bearer <access token>`，把使用者 ID 以 `X-Twitterlike-User-Id` 轉給內部服務；外部帶進來的 `X-Twitterlike-*` 一律移除。
- Redis 限流：登入註冊類以 IP 計 10 次/分；寫入 60 次/分；讀取 600 次/分。Redis 故障時放行。
- 一般請求逾時 `REQUEST_TIMEOUT`（30s）；`policy.Streams()` 中的串流 RPC 改用 `STREAM_TIMEOUT`（5m），反向代理立即 flush。
- email 未驗證的帳號呼叫 `Verified` 等級的 RPC 時回 `permission_denied`，錯誤 details 帶 `google.rpc.ErrorInfo{reason: "EMAIL_NOT_VERIFIED"}`，客戶端據此導向驗證頁。

### Auth
- access token 15 分鐘（含 `email_verified`），refresh token 30 天、每次使用都輪替；重複使用舊 refresh token 會撤銷同一系列的所有 token。
- JWT 金鑰：`head -c32 /dev/urandom | base64` 放入 `JWT_SIGNING_KEY`，並給新的 `JWT_KEY_ID`。
  輪替時把舊公鑰放進 `JWT_PREVIOUS_PUBLIC_KEYS`（`kid=base64公鑰`），等舊 access token 過期後再移除。公鑰：`GET /.well-known/jwks.json`。
- **Google 登入**：客戶端自行向 Google 取得 ID token（iOS：Google Sign-In SDK；Android：Credential Manager；Web：Google Identity Services），
  呼叫 `SignInWithGoogle`。auth 設定 `GOOGLE_CLIENT_IDS=<web>,<ios>,<android>`，未設定時回 `unimplemented`。建議帶 `nonce` 防重放。
  已有同 email 的密碼帳號時，**只有該 email 已驗證才自動合併**；否則回 `already_exists`，需先以密碼登入再 `LinkGoogle`。
- **Email 驗證**：註冊後寄出驗證碼；`VerifyEmail` 回傳已驗證狀態的新 access token（客戶端應立即替換）。
  驗證碼 15 分鐘有效、每組最多試 5 次、重寄間隔 60 秒、每 24 小時最多 5 次（`resource_exhausted` 附 `Retry-After`）。
  超過 `UNVERIFIED_ACCOUNT_TTL`（預設 7 天）未驗證的帳號會被刪除並發出 `UserDeleted`。
- **忘記密碼**：`RequestPasswordReset(email)` 寄出 `PASSWORD_RESET_URL?token=...`（1 小時有效、單次使用；不論帳號是否存在都回成功）。
  web 頁面呼叫 `ResetPassword(token, new_password)`；成功後所有登入都被登出，email 視為已驗證。
- 寄信：`MAIL_MODE=smtp` + `SMTP_ADDR`／`SMTP_USERNAME`／`SMTP_PASSWORD`／`MAIL_FROM`；`MAIL_MODE=log` 只寫日誌（開發用）。

- **刪除帳號**：`DeleteAccount` 需再次確認身分（有密碼的帳號用密碼；只用 Google 的帳號用新取得的 Google ID token），
  確認失敗回 `permission_denied`（與登入同樣嚴格限流）。立即刪除帳號資料並發出 `UserDeleted`（reason `USER_REQUESTED`）。

### 刪除帳號的資料清除
- 收到 `UserDeleted` 時：user 刪除個人檔案；graph 刪除追蹤關係並修正對方計數；tweet 刪除他的貼文、轉推、按讚與別人對他貼文的轉推並修正計數；
  timeline 刪除他的快取；notification 刪除他收到與造成的通知；media 刪除他上傳的檔案；dm 刪除他參與的所有對話（雙方都看不到）。
- 刪除後尚未過期的 access token（最多 15 分鐘）仍能通過 gateway。graph、tweet、notification、media、dm 以 `libs/tombstone` 處理：
  先寫入墓碑（等進行中的寫入交易結束）再清除資料，之後他的寫入一律回 `unauthenticated`（"account has been deleted"），
  因此不會留下刪除後才寫入的資料。

### User
- 個人檔案由 `UserRegistered` 建立（預設 handle `user_xxxxxxxx`），`UserDeleted` 時刪除。建立前 `GetMe` 回 `unavailable`，客戶端重試即可（通常 1 秒內）。
- 搜尋（`SearchUsers`）：handle 或顯示名稱包含查詢字串（不分大小寫、忽略開頭的 @），依 handle 完全相符、handle 開頭相符、
  顯示名稱開頭相符、其他排序；以 offset 分頁，最多翻到第 500 筆。部分比對以 `pg_trgm` 的 GIN 索引加速。
- handle 4–15 字元英數與底線、不分大小寫唯一；顯示名稱 ≤ 50 字、自我介紹 ≤ 160 字。頭像：註冊時可來自 Google；`SetAvatar(media_id)` 以自己上傳並處理完成的頭像設定（向 media 的 `GetMedia` 確認擁有者、用途、狀態），`RemoveAvatar` 移除。
- 所在地 ≤ 30 字（不可換行）；個人網站 ≤ 100 字、只接受 http(s) 且主機名稱含 `.`，沒寫 scheme 時補 `https://`。封面圖：`SetBanner(media_id)`（用途 `PROFILE_BANNER`）、`RemoveBanner`，檢查方式同頭像。

### Media
- 流程：`CreateUpload(purpose)` → 客戶端以 multipart POST 直傳物件儲存（先放 `form_fields`，最後放 `file`）→ `CompleteUpload(media_id)` → 以 `media_id` 使用（`SetAvatar`、`CreateTweet` 的 `media`）。
  檔案不經過 gateway。簽好的 policy 限定 key 與大小（`MEDIA_MAX_UPLOAD_BYTES`，預設 5 MiB），`MEDIA_UPLOAD_TTL`（預設 15 分鐘）後失效。
- 處理：支援 JPEG、PNG、WebP、GIF（第一格）；解碼前檢查尺寸（≤ 5,000 萬像素，防解壓縮炸彈），同時最多處理 2 張。
  依 EXIF orientation 轉正、透明處補白，重新編碼為 JPEG（因此不含 GPS 等 metadata）。
  頭像（`AVATAR`）置中裁成正方形、縮成 400×400；封面（`PROFILE_BANNER`）轉正後置中裁成 3:1、縮放成 1500×500；貼文圖片（`TWEET_IMAGE`）保持比例，長邊超過 2048 才縮小。
- 物件：`uploads/<id>`（原檔，私有，處理後刪除；bucket lifecycle 1 天後也會刪）、`avatars/<id>.jpg`、`banners/<id>.jpg`、`images/<id>.jpg`（公開，`Cache-Control: immutable`）。
  公開網址為 `MEDIA_PUBLIC_BASE_URL/<avatars|banners|images>/<id>.jpg`；正式環境前面接 CDN，bucket 權限與 lifecycle 由基礎設施設定（本機由 `S3_ENSURE_BUCKET=true` 建立）。
- 物件儲存位址：服務用 `S3_ENDPOINT`；簽給客戶端的上傳位址用 `S3_PUBLIC_ENDPOINT`（未設定時相同）。
- bucket：`S3_BUCKET` 放私人物件（`uploads/`、`dm/`）。設定 `S3_PUBLIC_BUCKET` 時公開物件（`avatars/`、`banners/`、`images/`、`videos/`）改放這個 bucket，
  給 GCS 這類只能整個 bucket 設權限的儲存服務用（此時 `MEDIA_PUBLIC_BASE_URL` 指向公開 bucket）；未設定時全部放 `S3_BUCKET`，以 bucket policy 只公開這些前綴（本機 MinIO）。
- 超過 `MEDIA_PENDING_RETENTION`（預設 24 小時）未完成的上傳，以及沒有用在貼文或私訊上的圖片，會被清除。
- 私訊圖片（`DM_IMAGE`）：處理同貼文圖片，存在不公開的 `dm/<id>.jpg`（`Cache-Control: private`）。`url` 是 SigV4 簽章網址（path-style，
  `S3_PUBLIC_ENDPOINT`），簽章時間對齊到 30 分鐘、有效 2 小時：同一時段內網址相同（瀏覽器可快取），取得後至少 1.5 小時可用。
  minio-go 的 presign 一律以當下時間簽章，所以自行實作（`internal/storage/presign.go`）。只有 dm 經 `BatchGetMedia` 取得網址，由 dm 負責檢查讀者是對話參與者。
  使用由 `DirectMessageSent.media_ids` 記錄（同時記下收件者）；任一方刪除帳號時，他傳的與別人傳給他的私訊圖片都刪除（對話已整個刪除）。
  群組訊息的圖片記下群組（`dm_group_id`，沒有收件者）；`DirectMessageGroupDeleted` 時刪除群組所有圖片，並記在 `deleted_dm_groups`：
  事件順序不保證（key 不同），之後才處理到的該群組的 `DirectMessageSent` 直接刪除圖片。
- 貼文圖片的使用由 `TweetCreated.media_ids` 記錄（之後不會被清除）；`TweetDeleted` 時刪除該貼文的圖片。
  tweet 只接受 6 小時內上傳的圖片，與 24 小時的清除之間留有事件延遲的餘裕。
- 影片（`TWEET_VIDEO`，MP4／MOV／WebM／MKV，≤ 140 秒，`MEDIA_MAX_VIDEO_BYTES` 預設 100 MiB）與 GIF 動畫（`TWEET_GIF`，≤ 60 秒，
  `MEDIA_MAX_GIF_BYTES` 預設 15 MiB）：`CompleteUpload` 把狀態改為 `PROCESSING` 並在背景轉檔，客戶端重複呼叫 `CompleteUpload` 直到 `READY`。
  - 以 ffmpeg 轉成 H.264（CRF 23、長邊 ≤ 1280、≤ 60 fps、套用旋轉、yuv420p）＋ AAC 立體聲（GIF 無聲）的 MP4（`+faststart`），去除 metadata，
    並以第一格產生封面 JPEG：`videos/<id>.mp4`、`videos/<id>.jpg`。
  - 輸入不受信任：ffprobe／ffmpeg 只允許 `file` 協定（擋下 HLS、concat 播放清單讀取其他檔案或網址），只接受白名單容器，轉檔時強制使用探測到的 demuxer；
    輸入長邊 ≤ 4096。同時只轉 1 個，每個最多 10 分鐘。
  - 失敗時狀態為 `FAILED`，`failure` 與 `CompleteUpload` 的 `invalid_argument` 訊息帶原因代碼（`UNSUPPORTED`、`TOO_LONG`、`TOO_LARGE`、`PROCESSING_FAILED`）。
  - 服務關閉時中斷的轉檔保持 `PROCESSING`；15 分鐘後再次呼叫 `CompleteUpload` 會重新開始（以 `processing_at` 區分，舊的結果不會覆寫）。
  - 需要 `ffmpeg`、`ffprobe`（本機 `apt install ffmpeg`）；找不到時服務照常啟動，但影片與 GIF 上傳回 `invalid_argument`。
    `deploy/Dockerfile` 的 distroless 映像沒有 ffmpeg，部署 media 時需要另外的基底映像（尚未處理）。

### Graph
- `Follow`／`Unfollow` 冪等（重複呼叫不重複計數、不重複發事件）；不能追蹤自己。
- 清單只回傳使用者 ID，客戶端以 `UserService.BatchGetProfiles` 取得個人檔案。
- 追蹤數與關係在同一交易更新；依 user_id 順序更新計數，互相追蹤同時發生時不會死結。
- 由 auth 事件維護已知使用者；帳號刪除時移除其所有關係（含封鎖、靜音）並修正對方計數。
- 封鎖：解除雙方追蹤（各自發 `UserUnfollowed`，timeline 與通知因此同步）再發 `UserBlocked`；之後雙方都不能追蹤對方（`permission_denied`）。
  解除封鎖不恢復追蹤。封鎖與追蹤取得同一對使用者的交易鎖，同時發生時不會在封鎖後留下追蹤。
- 靜音：只影響靜音者看到的內容，不改變追蹤；`GetRelationships` 只有靜音者自己看得到 `muting`。
- 每人最多封鎖、靜音各 10,000 人。`FilterHiddenUsers` 只給內部服務（timeline 過濾首頁）。
- 推薦追蹤（`ListSuggestedUsers`，最多 30 位）依序取三個來源、去重：你最近追蹤的 200 人各自追蹤的人（每人最多 200 位，
  依你追蹤的人中有幾位在追蹤他排序，附最多 2 位作為「X 和其他 N 人在追蹤」）→ 追蹤你但還沒回追的人 → 追蹤者最多的帳號（新帳號的首頁不會空白）。
  排除自己、已追蹤、任一方向封鎖、自己靜音的人。每次即時查詢，沒有快取或離線計算。

### Tweet
- 影片與 GIF：一則只能附加 1 個，且不能和圖片一起；`media` 帶 `type`（`IMAGE`／`VIDEO`／`GIF`）、封面與長度。
- 圖片：`CreateTweet` 帶最多 4 個 `media`（`media_id` + 替代文字 ≤ 1000 字）；有圖片時 text 可為空。tweet 以 media 的 `BatchGetMedia`
  確認擁有者、用途（`TWEET_IMAGE`）、狀態與上傳時間，並把網址、寬高存進自己的 `tweet_media`（`media_id` 為主鍵：一張圖只能用在一則貼文）。
- 回覆：`CreateTweet` 帶 `in_reply_to_tweet_id`；貼文含 `in_reply_to_user_id`、`conversation_id`（討論串第一則）、`reply_count`（直接回覆數，與回覆同交易維護）。
- 刪除：只有作者能刪，實際刪除；回覆保留並仍指向已刪除的貼文（客戶端顯示「此貼文已刪除」），不能再回覆已刪除的貼文。
- 帳號刪除（`UserDeleted`）時刪除該使用者所有貼文：每 1,000 則一個交易，並修正他人貼文的回覆數。
- 按讚：`LikeTweet`／`UnlikeTweet` 冪等；`like_count` 與按讚紀錄同交易維護；貼文刪除時按讚一併刪除。
- 書籤：`BookmarkTweet`／`UnbookmarkTweet` 冪等，對轉推時改為原文；只有本人看得到（`bookmarked` 欄位、`ListBookmarkedTweets`），
  沒有計數、不發事件。貼文刪除時書籤一併刪除；與作者之間有封鎖關係時不能加入，既有書籤在列表中略過。
- 釘選：`PinTweet`／`UnpinTweet`，每人最多釘選一則自己的貼文（不能是轉推），新的取代舊的；存在 tweet 的 `pinned_tweets`，貼文刪除時一併取消。
  `ListUserTweets` 第一頁（不含回覆）附上 `pinned_tweet`；貼文的 `pinned` 表示是否為作者目前釘選的。
- 投票：`CreateTweet(poll)` 附加 2–4 個選項（每個 ≤ 25 字）、期間 5 分鐘到 7 天，不能和媒體一起；存在 `polls`／`poll_options`（票數）／`poll_votes`（誰投了哪個）。
  `VotePoll` 每人一票、不能更改，作者不能投；已結束 `POLL_CLOSED`、已投過 `ALREADY_VOTED`（`FAILED_PRECONDITION`）。
  讀者沒投過、不是作者、且尚未結束時 `results_hidden`（各選項票數為 0，總票數照給）。帳號刪除時移除其投票紀錄，票數保留。
- 編輯：`EditTweet` 只改文字（提及、標籤重新解析，搜尋以新文字為準），發文後 30 分鐘內、最多 5 次，轉推不能編輯；
  超過時限或次數回 `FAILED_PRECONDITION`（reason `EDIT_WINDOW_CLOSED`／`EDIT_LIMIT_REACHED`）。之前的版本存在 `tweet_edits`，`ListTweetEdits` 列出所有版本。
  貼文帶 `edit_count`、`edit_time`、`editable_until`；`TweetEdited` 帶新增的提及，notification 據此通知（移除的提及不撤回通知）。
- 個人頁「媒體」分頁：`ListUserTweets(media_only)` 列出附有圖片、影片或 GIF 的貼文（含回覆、不含轉推），不提供 `pinned_tweet`。
- 轉推：轉推本身是一則 text 為空的貼文（`retweet_of_tweet_id` 指向原文），每人對同一則原文最多一則；對轉推按讚、回覆、轉推都會改為原文。
  回傳轉推時附上原文（`retweeted_tweet`）；刪除原文時其轉推一併刪除。
- 引用：`CreateTweet` 帶 `quote_tweet_id`，引用本身是一則一般貼文（`quoted_tweet_id` 指向原文，對象是轉推時改為原文），text 仍不可為空白；
  與原文作者之間有封鎖關係時不能引用。原文的 `quote_count` 與引用同交易維護（刪除引用、刪除帳號時修正）。
  讀取時附上被引用的貼文（`quoted_tweet`，一層）；原文已刪除或作者與讀者有封鎖關係時不附，但 `quoted_tweet_id` 保留。
  `ListQuoteTweets` 列出引用某則貼文的貼文；`TweetCreated` 帶 `quoted_tweet_id`／`quoted_user_id`，notification 據此產生 `QUOTE` 通知。
- `liked`、`retweeted` 依呼叫者而定（未登入為 false）；內部服務呼叫時以 `authctx.Interceptor` 轉傳使用者身分。
- @提及：發文時解析 `@handle`（前面不能緊接字母、數字、底線，排除 email），取前 10 個不同的 handle 向 user 服務查詢
  （`BatchGetProfilesByHandle`，只給內部服務），以 user_id 與 code point 範圍存在貼文中（`mentions`），改 handle 後連結仍正確。
  找不到的 handle 只是一般文字。user 服務無法使用時發文回 `unavailable`，由客戶端重試。
- 封鎖：依 graph 事件維護封鎖關係副本。雙方之間不能回覆、按讚、轉推（`permission_denied`）；
  讀取時略過與讀者有封鎖關係的作者（含被轉推的原文作者、回覆列表），查看對方個人頁面貼文回 `permission_denied`。
- #標籤：`#` 或全形 `＃` 後的字母、數字、底線（中文算字母），前面不能緊接字母、數字、底線、`&`、`#`，不能全是數字與底線，最多 100 字。
  發文時把小寫、不重複的標籤存進 `hashtags`（GIN 索引，供搜尋）；回傳的 `hashtags` 位置在讀取時由 text 解析。
  加入此欄位前的貼文由 migration 以近似的正規表示式回填。
- 熱門標籤（`ListTrendingHashtags`）：最近 24 小時（以 Snowflake ID 範圍查詢）不含轉推的貼文，依使用人數（同一人多則只算一次）、
  貼文數排序，最多 30 個；顯示寫法取最近一則貼文的原文。每個實例在記憶體快取 1 分鐘，同時到期的請求只統計一次。
- 搜尋（`SearchTweets`）：以空白切詞，text 須包含每一個詞（不分大小寫，萬用字元照字面比對），含回覆、不含轉推，最新在前。
  以 `pg_trgm` 的 GIN 索引做部分比對，因此中文等不以空白分詞的語言也能搜尋；1–2 個字的詞無法用索引縮小範圍，資料量大時較慢。
  以 `#` 開頭的詞只比對標籤（完全相符，`#go` 不會找到 `#golang`），走標籤索引。
  與讀者有封鎖關係的作者不出現；靜音的人仍會出現（tweet 沒有靜音關係）。
- `BatchGetTweets`、`BatchListRecentTweetIds` 只給內部服務。

### Timeline 與 fanout
- Redis：`tl:home:{user}`（首頁，保留 800 則）、`tl:user:{author}`（作者近期貼文，保留 200 則），只存貼文 ID。
  Snowflake ID 超過 float64 精度，因此 score 皆為 0、成員為 19 位數補零 ID，以 BYLEX 排序與分頁。
- fanout：`TweetCreated` → 寫作者近期貼文與自己的首頁，再推給追蹤者（追蹤者數 ≥ `CELEBRITY_FOLLOWER_THRESHOLD` 的大帳號不推，回覆不推）；
  `UserFollowed` → 回填對方近期 50 則；`UserUnfollowed` → 移除；`TweetDeleted` → 移除作者自己的副本；`UserDeleted` → 刪除該使用者的資料。
- timeline 讀取：首頁 + 追蹤中的大帳號近期貼文（graph `ListPopularFollowing`）合併去重，向 tweet、user 批次取資料，略過已刪除的貼文或作者。
  graph 故障時降級為只回傳首頁中的內容。
- **重建**：從資料來源重建過的 set 帶有完整標記（成員 `~`）。沒有標記的（新使用者、或 Redis 遺失資料）在使用前自動重建：
  首頁由 graph 的追蹤清單與 tweet 的近期貼文重建，作者近期貼文由 tweet 重建；重建失敗時用現有內容回應，下次再試。
- 轉推與一般貼文一樣推送；同一則內容（原文與其轉推）在一頁中只顯示最新的一則。轉推項目附 `retweeted_tweet_author`。
- 讀取時向 graph `FilterHiddenUsers` 查詢本頁作者中應隱藏的人（封鎖、被封鎖、靜音），略過其貼文與轉推；graph 故障時不過濾。
  推送不受影響，因此解除靜音後內容立即恢復。
- `CELEBRITY_FOLLOWER_THRESHOLD`（預設 10000）在 timeline 與 fanout 必須設定相同。
- **即時更新**（`WatchHomeTimeline`）：fanout 推送時在同一個 pipeline 中 `PUBLISH tl:ev:home:{user}`，作者發文時 `PUBLISH tl:ev:user:{author}`。
  串流訂閱自己的首頁 channel 與追蹤中大帳號的作者 channel（大帳號不推送），收到訊號後重新計算比 `since_tweet_id` 新的項目數
  （與讀取同樣的 hydrate 與過濾，不含自己的貼文，最多 20），改變時才送出。訊息只是「可能有變動」的訊號，漏掉或重複都不影響正確性。
  每個 timeline 行程只用一條 pub/sub 連線（`store.Subscriber`），依 channel 的訂閱數 SUBSCRIBE／UNSUBSCRIBE。

### Notification
- 類型：追蹤（`FOLLOW`）、按讚（`LIKE`）、轉推（`RETWEET`）、回覆（`REPLY`，`tweet` 為回覆本身）、
  @提及（`MENTION`，被回覆者已收到 `REPLY` 時不重複）。自己對自己的行為不通知。
- 通知 ID 即產生它的事件 ID（時間排序、重送冪等；同一收件者內唯一）；同一人對同一則貼文的同類行為只保留一則。
- 封鎖：雙方既有通知刪除、之後互不產生。靜音：不產生新的，既有的隱藏（解除靜音後恢復）。
- 取消追蹤／按讚、取消轉推、刪除貼文時撤回對應通知。列表略過行為者或貼文已不存在的通知。
- 已讀以「最後已讀 ID」記錄（只會前進）；`GetUnreadNotificationCount` 上限 999。
- **即時更新**（`WatchUnreadNotificationCount`）：`notifications`、`read_state`、`hidden_actors` 的 trigger 在交易提交時
  `NOTIFY notification_unread, '<user_id>'`（涵蓋產生、撤回、已讀、封鎖、靜音所有路徑）。每個行程以一條連線 `LISTEN`，
  分送給該使用者的串流，重新計算未讀數，改變時才送出；LISTEN 斷線重連後所有串流都重新計算。

### 列表

- `ListService` 由 graph 提供（同一個資料庫）：`lists`、`list_members`（成員數讀取時計算）。每人最多 20 個列表（`LIST_LIMIT_REACHED`），每個列表最多 100 人（`LIST_FULL`）。
- 私人列表只有擁有者看得到，其他人一律 `NOT_FOUND`；修改別人的公開列表 `PERMISSION_DENIED`。加入成員與封鎖取同一把成對鎖：
  有封鎖關係時不能加入，封鎖時雙方從彼此的列表移除。帳號刪除時刪除其列表與成員資格。
- `TimelineService.GetListTimeline`：以讀者身分取得成員（私人列表的檢查在 graph），合併各成員在 Redis 的近期貼文（`tl:user:<id>`，不含回覆），
  沒有完整標記的成員先從 tweet 重建；與首頁相同的 hydrate（略過封鎖、靜音、看不到的受保護貼文）。不另外推送，所以列表數量不影響發文成本。

### 私人帳號（受保護的帳號）
- graph 是唯一來源：`protected_users` 與 `follow_requests`。追蹤受保護的帳號改為送出請求（`FollowResponse.requested`），
  核准時建立追蹤並發出一般的 `UserFollowed`（fanout 據此補進首頁）。`Unfollow` 也取消請求；封鎖與刪除帳號移除雙方的請求。
- 改為公開時在同一交易核准所有請求（追蹤數已達上限的略過）。`Follow` 以 `FOR SHARE` 鎖住受保護的標記，改為公開時
  刪除標記會等進行中的請求寫入完成，不會漏掉請求；鎖順序一律是「受保護的標記 → 這對使用者」。
- `UserProtectionChanged` 讓 user 更新 `Profile.protected`（顯示鎖頭）、tweet 更新副本。tweet 在 `hydrate`（所有讀取路徑：
  單則、列表、搜尋、首頁、通知）中，對副本中的受保護作者以讀者身分呼叫 graph `GetRelationships` 確認是否追蹤；
  未登入或 graph 無法使用時當作沒有追蹤（寧可少顯示）。公開帳號不會呼叫 graph。
- 直接要求看不到的資源回 `PERMISSION_DENIED`，`ErrorInfo.reason` 為 `PROTECTED`（tweet：單則、個人頁貼文、喜歡、回覆、引用、
  按讚者、轉推者；graph：追蹤者與追蹤中清單）。受保護的貼文不計入熱門標籤，不能被轉推或引用（作者本人除外）。

### DM（私訊）
- 每對使用者一個對話，以 `(user_low, user_high)` 識別；`participants` 每位參與者一列（收件匣排序、最新訊息、已讀位置）。
  傳送在同一交易寫入訊息並更新兩列（固定順序，互傳不死結）；傳送者自己的訊息視為已讀。
- 誰能傳給你：任一方封鎖時雙方都不能傳（既有訊息保留）。追蹤你的人、你曾傳過訊息給他的人、你接受過他請求的人直接進收件匣；
  其他人在你接受訊息請求時（`settings.allow_message_requests`，沒有列時預設 true）成為「訊息請求」：收件者那一列 `participants.is_request`，
  不在收件匣（`ListConversations` 的 `folder`）、不算未讀（另外計 `request_count`）。接受（`AcceptMessageRequest`）或回覆後變成 false，不再變回。
  請求被接受前，傳送者看不到已讀（`peer_last_read_message_id` 為 0）、不能附加圖片（`MESSAGE_REQUEST_TEXT_ONLY`）；刪除請求用 `DeleteConversation`。
  關閉訊息請求後，尚未接受的請求保留，但對方不能再傳。傳送時同步呼叫 graph
  `GetRelationships`（以傳送者身分）與 user `GetProfile`，不保存副本，因此封鎖立即生效；graph 無法使用時傳送失敗（`unavailable`）。
  `PERMISSION_DENIED` 的 `ErrorInfo.reason` 為 `DM_DENIED_REASON_BLOCKED`／`DM_DENIED_REASON_NOT_ALLOWED`。
- 已讀以每個對話的「最後已讀訊息 ID」記錄（只會前進）；未讀對話數上限 99，每個對話的未讀數上限 99。
- 圖片：`SendDirectMessage` 帶最多 4 個 `media`（`DM_IMAGE`，替代文字 ≤ 1000 字）；有圖片時 text 可為空。以 media 的 `BatchGetMedia`
  確認擁有者、用途、狀態與上傳時間（6 小時內），寬高與替代文字存在 `message_media`（`media_id` 唯一：一張圖只能用在一則訊息），
  不能用時回 `failed_precondition`（reason `MEDIA_NOT_USABLE`）。讀取時每頁以一次 `BatchGetMedia` 取得簽章網址；media 無法使用時網址為空、訊息照常回傳。
- 收回（對雙方）：自己的訊息、24 小時內（`UNSEND_WINDOW_CLOSED`）。保留一列（`unsent_at`）顯示「已收回」，清除文字、刪除 `message_media`，
  並發出 `DirectMessageUnsent`，media 刪除圖片檔。收回的訊息不算未讀（避免看不到內容的未讀）；限時是為了之後的檢舉能保留證據。
- 刪除（只對自己）：單則訊息記在 `hidden_messages`；刪除對話把 `participants.cleared_message_id` 設為目前最新一則（並標示已讀），
  在有新訊息前不出現在列表。列表的最後一則是自己看得到的最新一則（`LEFT JOIN LATERAL`）。
- 收回（兩位參與者）與自己刪除時更新 `participants.changed_at`（trigger 送出 NOTIFY），`WatchInbox` 的 `change_version` 隨之改變，其他分頁、裝置重新取得。
- 群組（`groups`、`group_members`、`group_messages`）：3–50 人。只能加入加入者能直接傳訊息的人（`denied` 不是訊息請求），
  任何成員可以加人，改名、移除、設定管理員限管理員；最後一位管理員退出時最早加入的成員接任，最後一位成員退出時刪除群組。
  新成員只看得到 `joined_message_id`（加入時的系統訊息）之後的訊息；退出、被移除時刪除成員列（`inbox_changes` 記錄時間供 change_version）。
  系統訊息是 `kind` 非 0 的 `group_messages`（`GroupEventType`），不算未讀。訊息 ID 與一對一來自同一個產生器，
  對話列表各取一頁後依最新訊息 ID 合併。新訊息、已讀時以 `NotifyGroupMembers` 通知所有成員；成員之間的封鎖不影響同在一個群組。
  媒體一次只能用在一則訊息：一對一與群組都先寫入 `media_uses`。群組訊息的 `DirectMessageSent` 帶 `group_id`（recipient_id 為 0）。
  收回、刪除、正在輸入、檢舉同一對一，以 `group_id` 指定群組：收回後 `TouchGroupMembers` 讓所有成員的 change_version 前進；
  自己刪除記在 `group_hidden_messages`、刪除對話用 `group_members.cleared_message_id`（仍是成員）；正在輸入寫入 UNLOGGED 的 `group_typing`
  並通知所有成員（`TypingIndicator.group_id`）。已停權成員的一般訊息在列表、最新一則、未讀數中略過（查詢時看 `suspended_users`），
  停權狀態改變時讓他所在群組的其他成員重新取得。刪除帳號時以 `afterLeave` 移出每個群組（不寫系統訊息，必要時自動指定管理員），
  再分批刪除他在群組中傳的一般訊息（含已離開的群組）。群組刪除時發出 `DirectMessageGroupDeleted`（key 為群組 ID）。
  你封鎖的成員的訊息由客戶端以 graph 的關係摺疊（dm 不保存封鎖副本）。
- 靜音：dm 以 `UserMuted`／`UserUnmuted` 維護副本（`muted`），靜音的人仍可傳訊息（對方不會知道），
  但對話不計入未讀對話數與訊息請求數，列表與對話標示 `muted`；變更時 NOTIFY 讓 `WatchInbox` 重新計算。
- 「正在輸入…」：`SetTyping` 寫入 UNLOGGED 的 `typing`（到期時間 7 秒，客戶端持續輸入時每 4 秒更新；停止、傳送時刪除），
  trigger 送出 `dm_inbox` NOTIFY 給對方，`WatchInbox` 的 `typing` 列出未過期的人；過期由客戶端依 `expire_time` 隱藏，不另外送出更新。
  對方看不到時（封鎖、停權、訊息請求未接受）不寫入。gateway 以獨立的限流類別 `typing`（每分鐘 30 次）計，不占寫入額度。
- 檢舉（moderation 的 `ReportDirectMessage`）：moderation 以檢舉者身分呼叫 dm 的內部 RPC `GetDirectMessage`（gateway 不開放），
  只有收件者（群組：看得到這則訊息的其他成員）能檢舉、已收回的與系統訊息不能檢舉；案件只快照這一則的文字與圖片數（`cases.dm_message_id`、`message_text`），管理者看不到對話其他內容與圖片。
  處置只有不處置或停權傳送者（訊息只有雙方看得到，收件者可以自己刪除）。
- 事件：每則訊息在同一交易以 outbox 發出 `DirectMessageSent`、收回時發出 `DirectMessageUnsent`（`dm.events.v1`，key 為傳送者）；
  群組刪除時發出 `DirectMessageGroupDeleted`（key 為群組 ID）。
- **即時更新**（`WatchInbox`）：`participants` 的 trigger `NOTIFY dm_inbox` 給兩位參與者；串流送出未讀對話數、最新訊息 ID、
  對方已讀的版本（對方最後一次已讀的時間），任一改變時客戶端重新取得列表與目前開啟的對話。`WATCH_MIN_INTERVAL` 預設 500ms。

### 即時更新串流（共通）
- `libs/live`：`PGListener` 以一條連線 `LISTEN` 一個 channel（notification、dm 共用）；`Hub` 依 key 分送訊號（同一訂閱者的連續訊號合併）；`Watch` 先送出目前的值，之後收到訊號時重新計算、只在改變時送出，
  兩次計算至少間隔 `WATCH_MIN_INTERVAL`（timeline 3s、notification 1s、dm 500ms）。重新計算失敗只記錄，保留上次的值。
- 串流在 `WATCH_MAX_DURATION`（預設 4m，隨機縮短最多 10%）後正常結束，客戶端重新呼叫：以新的 access token 重新驗證，也避免
  長連線卡在中間代理的閒置逾時（Node fetch 預設 300s 沒有資料就中斷）。gateway 的 `STREAM_TIMEOUT` 須大於此值。

### API 回歸測試與 testboard
- 目的：主動執行的回歸測試（本機；staging 之後加入），不在 CI 每次 push 時執行。每個測試是一個完整功能，經 gateway 呼叫真的服務，
  一個功能是一條 trace，testboard 顯示它經過的每個服務、RPC 與 Kafka 事件。
- 寫法（`apitest/*_test.go`，build tag `apitest`）：`f := harness.Feature(t, "貼文", "發文出現在追蹤者的首頁")`，再以 `f.Step("名稱", func(s *harness.S) {...})`
  分成幾個步驟。步驟中用 `s.As(user)`／`s.Anon()` 的 client 呼叫 API（自動帶上指向該步驟的 `traceparent`），以 `s.Must`、`s.ExpectCode`、`s.Fatalf` 判斷結果，
  最終一致的結果（首頁、通知）用 `s.Eventually`。`s.NewUser` 註冊並以 Mailpit 中的驗證碼驗證 email。
- 執行：`testboardctl run`（`make apitest`）先在 testboard 開始一次執行，再以 `TESTBOARD_URL`、`TESTBOARD_RUN_ID` 執行 `go test -tags apitest ./apitest/`；
  harness 回報每個功能（含 trace ID）與步驟。直接 `go test -tags apitest ./apitest/` 也可以，只是不記錄。
- testboard 的 `POST /v1/traces`（OTLP/HTTP）只保留已登記的 trace 的 span；功能結束後再接收 `SPAN_GRACE`（預設 30s），讓較晚結束的非同步處理也收得到。
  `OTLP_FORWARD_ENDPOINT` 設定時，收到的請求原樣轉送（本機給 Jaeger）。testboard 自己不輸出 span。
- 網頁：總覽（功能 × 最近 20 次執行，及最近一次經過的服務）、單次執行、功能的 trace 時間軸（預設隱藏資料庫與快取的 span；
  功能失敗時，在失敗的步驟中標出最早開始、底下沒有其他錯誤的錯誤 span 作為「最可能的原因」）。樣式取自 design-tokens：
  `services/testboard/scripts/tokens.sh` 依 `design-tokens.version` 產生 `internal/web/static/tokens.css`。
- 尚未部署：staging 的執行（Kubernetes Job、網頁上的執行按鈕、Mailpit、IAP）是下一階段。

### 事件
- 生產端在業務交易中 `outbox.Enqueue`，由 `outbox.Relay` 送進 Kafka（header：`event-id`、`event-type`；key 為使用者 ID 以保證同一人的事件有序）。
- 消費端 `libs/consumer` 依 `event-type` 分派，處理完才提交 offset。暫時性錯誤會重試（暫停後續事件以保持順序），`consumer.Permanent` 包裝的錯誤記錄後略過。

| Topic | 事件 |
|---|---|
| `auth.events.v1` | `UserRegistered`、`UserDeleted` |
| `graph.events.v1` | `UserFollowed`、`UserUnfollowed`、`UserBlocked`、`UserUnblocked`、`UserMuted`、`UserUnmuted`、`UserProtectionChanged` |
| `tweet.events.v1` | `TweetCreated`（含回覆、轉推、提及的使用者）、`TweetEdited`（新增的提及）、`TweetDeleted`、`TweetLiked`、`TweetUnliked` |

## 部署注意事項

目前只有本機開發環境（Kubernetes／Helm 尚未建立）。第一次部署時：

- Kafka topic 要先建立（正式環境不自動建立）：`auth.events.v1`、`graph.events.v1`、`tweet.events.v1`、`user.events.v1`、
  `moderation.events.v1`、`dm.events.v1`。user、moderation、dm 都會發事件，需要 Kafka producer。
- 各服務需要的上游網址（見各服務的 `make run-*`）：media 需要 `USER_URL`；notification 需要 `GRAPH_URL`；dm 需要 `MEDIA_URL`
  （另有 `GRAPH_URL`、`USER_URL`）。gateway 需要 Kafka 與 Redis（停權名單）。
- media 的映像需要 ffmpeg／ffprobe（目前的 distroless 映像沒有）。bucket 中 `dm/` 不可公開讀取。
- 部署後執行一次 `authctl suspensions republish`，補齊各服務的停權副本（`NODE_ID` 不可與 auth 相同，預設 1023）。
- dm 訂閱 `graph.events.v1` 建立靜音副本，只涵蓋 Kafka 保留期內的事件（見已知限制）。

## 已知限制


- 熱門帳號的追蹤數、熱門貼文的回覆／按讚／轉推數都是單列更新，大量同時寫入時會成為瓶頸；量大時改為分片計數或 Redis 累計。
- 刪除原文時其轉推、按讚在同一交易刪除；極熱門的貼文會是大交易。
- 刪除帳號是立即的，沒有停用期與復原。通知不合併（「A 和其他 5 人」），也還沒有推播。
- 取消追蹤只移除對方最近 200 則；更舊的會隨首頁上限自然淘汰。刪除貼文時，追蹤者首頁中的副本於讀取時略過，該頁可能少於要求則數。
- fanout 逐一處理事件，追蹤者很多的推送會延遲後續事件；之後依 partition 平行處理，並只推給近期活躍使用者。
- 封鎖關係在 tweet、notification 是事件同步的副本，封鎖後約 1 秒內（Kafka 延遲）對方仍可能按讚或回覆；graph 的追蹤限制是即時的。
- 首頁的靜音、封鎖在讀取時過濾，被過濾的項目讓該頁少於要求則數；大量靜音追蹤中的人時首頁可能偏空。
- 熱門標籤每次重新統計 24 小時內所有帶標籤的貼文；量大時改為事件驅動的計數（例如 Redis 依小時分桶）。不過濾封鎖與靜音的人，也沒有濫用偵測。
- 搜尋是子字串比對，沒有相關性排序、斷詞、同義詞或錯字容忍；量大時改用專門的搜尋引擎（以事件同步索引）。
- @提及只在發文時解析；之後才註冊或改成該 handle 的使用者不會被連結。
- 即時更新：首頁新貼文數在刪除貼文後要到下一次變動或重新連線才扣除；串流期間新追蹤的大帳號在重新連線後才納入。
  每個串流在每次訊號時都會向 tweet、user、graph 取資料（有最短間隔）；同時在線的人很多時，大帳號發文會讓所有追蹤者的串流同時重新計算。
- 私人帳號：成為受保護之前的轉推與引用保留（讀取時對非追蹤者略過）；追蹤請求不會產生通知（在追蹤請求頁查看），
  核准後對方也不會收到通知。改為受保護後約 1 秒內（Kafka 延遲）tweet 仍以公開處理。
- 私訊：沒有表情回應。「正在輸入」沒有開關可關閉。群組成員刪除帳號時其他成員不會看到系統訊息（成員列表直接少一人）；
  他做過的系統訊息（建立、加入…）保留。第 1 階段（contracts/v0.37.0）傳到群組的圖片沒有記下群組，群組刪除時不會一起刪除
  （留到傳送者刪除帳號）。dm 的靜音副本只從 Kafka 保留期內的事件建立
  （新部署沒有影響；對既有環境首次部署時，保留期之前的靜音不會反映在私訊上）。檢舉私訊時管理者看不到圖片（只知道張數）。
  訊息以明文存放（沒有端對端加密）。對話列表每頁對每個對話計算未讀數。
- 推薦追蹤每次即時查詢（共同追蹤最多 200×200 列）；查詢變慢時改為離線計算或快取。
- 停權：追蹤數仍包含停權的帳號；gateway 的 Redis 無法使用時停權檢查放行（與限流相同，最多 access token 效期 15 分鐘）。
- 即時更新（只影響開發環境）：HTTP/1.1 下每個分頁佔一條連線（瀏覽器每網域上限 6 條），正式環境用 HTTP/2 不受影響；
  需要時可用 BroadcastChannel 讓分頁共用一條。
