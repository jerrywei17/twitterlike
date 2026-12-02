# twitterlike/backend

後端微服務 monorepo。整體架構與跨 repo 協作原則見 workspace repo（`twitterlike/workspace`）的 README。

技術棧與架構：[docs/tech-stack.md](docs/tech-stack.md)

## 結構
- `contracts/`：API 唯一定義來源（Protobuf），合併後打 tag `contracts/vX.Y.Z`
- `gen/`：`buf generate` 產物（commit 進 repo，勿手改）
- `services/`：各自獨立部署、各自的資料庫。目前已有：`gateway`、`auth`、`user`、`graph`、`tweet`、`timeline`（含 `fanout` worker）
- `libs/`：基礎設施共用（config、log、idgen、authctx、jwtauth、server、pgxutil、kafkax、redisx、rpcclient、pagetoken、outbox、inbox、consumer、testutil），不放業務邏輯
- `deploy/Dockerfile`：所有服務共用（`--build-arg SERVICE=<name>`）

## 本機開發

需要：Go（版本見 `go.mod`）、[buf](https://buf.build)、Docker。
sqlc 與 protoc 外掛以 `go.mod` 的 `tool` 鎖定版本，不需另外安裝。

```bash
# 在 workspace 根目錄起基礎設施（含 Mailpit：本機信件可在 http://localhost:8025 查看）
docker compose up -d

# 在 backend/
make db-create      # 為每個服務建立獨立 database
make run-tweet      # 啟動 tweet 服務於 :8081（自動 migrate；outbox relay 把事件送進 Kafka）
make run-auth       # 啟動 auth 服務於 :8082（使用 Makefile 內的開發用 JWT 金鑰）
make run-user       # 啟動 user 服務於 :8083（消費 auth 事件建立個人檔案）
make run-graph      # 啟動 graph 服務於 :8084（追蹤關係）
make run-timeline   # 啟動 timeline 服務於 :8085（首頁 timeline 讀取）
make run-fanout     # 啟動 fanout worker（健康檢查 :8086；消費事件寫入 Redis timeline）
make run-gateway    # 啟動 gateway 於 :8080（對外入口；需先啟動 auth、tweet、user、graph、timeline）
make generate       # 改了 .proto 或 queries/*.sql 後重新產生
make test           # 含 testcontainers 整合測試（需要 Docker）
make test-short     # 只跑不需 Docker 的測試
```

### Gateway
客戶端（web / mobile-bff）只打 gateway（:8080），不直接連內部服務。gateway 負責：
- 只轉發 `services/gateway/internal/policy` 表上開放的 RPC，其餘回 `not_found`。**新增對外 RPC 時要在這張表加一行。**
- 驗證 `Authorization: Bearer <access token>`，把使用者 ID 以 `X-Twitterlike-User-Id` 轉給內部服務；外部帶進來的 `X-Twitterlike-*` 一律移除。
- Redis 限流（登入註冊類以 IP 計 10 次/分；寫入 60 次/分；讀取 600 次/分）。Redis 故障時放行。
- **email 未驗證的帳號只能讀**：寫入 RPC 使用 `Verified` 等級（`policy_test` 會檢查），未驗證時回 `permission_denied`，
  錯誤 details 帶 `google.rpc.ErrorInfo{reason: "EMAIL_NOT_VERIFIED"}`，客戶端據此導向驗證頁。

```bash
curl -XPOST localhost:8080/twitterlike.tweet.v1.TweetService/CreateTweet \
  -H 'Content-Type: application/json' -H "Authorization: Bearer $ACCESS_TOKEN" \
  -d '{"text":"hello"}'
```

直接打內部服務（除錯用，Connect 支援 HTTP/JSON）：

```bash
curl -XPOST localhost:8081/twitterlike.tweet.v1.TweetService/CreateTweet \
  -H 'Content-Type: application/json' -H 'X-Twitterlike-User-Id: 42' \
  -d '{"text":"hello"}'
```

`X-Twitterlike-User-Id` 正式環境由 gateway 驗證 JWT 後填入（見 `libs/authctx`）。

註冊 / 登入（不需事先登入）：

```bash
curl -XPOST localhost:8082/twitterlike.auth.v1.AuthService/Register \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse"}'
curl localhost:8082/.well-known/jwks.json   # gateway 驗章用的公鑰
```

### JWT 金鑰
- 產生：`head -c32 /dev/urandom | base64`，放入 `JWT_SIGNING_KEY`，並給一個新的 `JWT_KEY_ID`。
- 輪替：換上新金鑰與新 kid，把舊公鑰放進 `JWT_PREVIOUS_PUBLIC_KEYS`（`kid=base64公鑰`），
  等舊 access token 全部過期（預設 15 分鐘）後再移除。

### Google 登入
客戶端自行向 Google 取得 **ID token**，再呼叫 `AuthService/SignInWithGoogle`（經 gateway）。後端只驗證 ID token，不處理 OAuth redirect、不需要 client secret。

| 客戶端 | 取得 ID token 的方式 |
|---|---|
| iOS | Google Sign-In SDK（`GIDSignIn`） |
| Android | Credential Manager + Sign in with Google |
| Web | Google Identity Services；或由 Next.js server 走 authorization code flow 後取出 `id_token` |

設定：
1. 在 Google Cloud Console 為 Web、iOS、Android 各建立一個 OAuth client ID。
2. auth 服務設定 `GOOGLE_CLIENT_IDS=<web>,<ios>,<android>`（ID token 的 `aud` 必須是其中之一）。未設定時回 `unimplemented`。
3. 建議客戶端產生隨機 `nonce`，要求 ID token 時帶入，呼叫 RPC 時一併送出（防重放）。

帳號合併規則：以 Google 的 `sub` 識別帳號。若已有同 email 的密碼帳號，**只有在該 email 已驗證時才自動合併**；
否則回 `already_exists`，使用者需先以密碼登入，再呼叫 `AuthService/LinkGoogle` 綁定（防止他人預先以該 email 註冊來接管帳號）。

### Email 驗證
- 註冊後自動寄出 6 位數驗證碼（寄送失敗不影響註冊，可再呼叫 `SendEmailVerification` 重寄）。
- `VerifyEmail` 輸入驗證碼，回傳已驗證狀態的新 access token（客戶端應立即替換）；`GetAccount` 可查 `email_verified`。
- 驗證碼 15 分鐘有效、每組最多試 5 次、重寄間隔 60 秒、每 24 小時最多寄 5 次（`RESOURCE_EXHAUSTED` 附 `Retry-After`）。
- 註冊超過 `UNVERIFIED_ACCOUNT_TTL`（預設 7 天）仍未驗證的帳號會被刪除，並發出 `UserDeleted` 事件。

### 忘記密碼
- `RequestPasswordReset(email)` 寄出重設連結 `PASSWORD_RESET_URL?token=...`（web 頁面，1 小時有效、單次使用）。
  不論帳號是否存在都回成功；每帳號 60 秒最多一次、每天最多 5 次。
- web 頁面呼叫 `ResetPassword(token, new_password)`。成功後該帳號所有登入都會被登出，email 視為已驗證。
- 寄信設定：`MAIL_MODE=smtp` + `SMTP_ADDR` / `SMTP_USERNAME` / `SMTP_PASSWORD` / `MAIL_FROM`；
  `MAIL_MODE=log` 只把信寫進日誌（預設，僅供開發）。`make run-auth` 使用本機 Mailpit。

### 事件
- 生產端：在業務交易中 `outbox.Enqueue`，由 `outbox.Relay` 送進 Kafka（header：`event-id`、`event-type`）。
- 消費端：`libs/consumer` 依 `event-type` 分派；處理函式以 `inbox.Process` 去重，並與資料變更在同一個交易。
  暫時性錯誤會重試（暫停該批後續事件以保持順序），`consumer.Permanent` 包裝的錯誤記錄後略過。
- 目前的事件：`auth.events.v1`（`UserRegistered`、`UserDeleted`）、`tweet.events.v1`（`TweetCreated`、`TweetDeleted`）、
  `graph.events.v1`（`UserFollowed`、`UserUnfollowed`）。

### User
- 個人檔案由 `UserRegistered` 事件建立（預設 handle `user_xxxxxxxx`），`UserDeleted` 時刪除。
  建立前 `GetMe` 回 `unavailable`，客戶端重試即可（通常 1 秒內）。
- handle：4–15 字元英數與底線、不分大小寫唯一、有保留字。頭像目前只來自 Google，之後由 media 服務上傳。

### Graph
- `Follow` / `Unfollow`（需已驗證 email，冪等）、`ListFollowers` / `ListFollowing`（分頁，最新在前）、
  `GetFollowCounts`、`GetRelationships`（追蹤按鈕狀態）。
- 清單只回傳使用者 ID，客戶端以 `UserService.BatchGetProfiles` 取得個人檔案。
- 追蹤數與關係在同一交易更新；依 user_id 順序更新計數避免互相追蹤時死結。每人最多追蹤 5,000 人。
- 由 auth 事件維護已知使用者；帳號刪除時移除其所有關係並修正對方計數。

### Tweet
- `CreateTweet`（`in_reply_to_tweet_id` 非 0 為回覆）、`GetTweet`、`DeleteTweet`（只有作者能刪）、
  `ListUserTweets`（個人頁面，最新在前；預設不含回覆，`include_replies` 為回覆分頁）、`ListReplies`（直接回覆，最早在前）。
  `BatchGetTweets` 只給內部服務。
- 回覆帶 `in_reply_to_tweet_id`、`in_reply_to_user_id`、`conversation_id`（討論串第一則）；`reply_count` 為直接回覆數，與回覆同交易維護。
- 刪除是實際刪除；回覆保留並仍指向已刪除的貼文（客戶端顯示「此貼文已刪除」），不能再回覆已刪除的貼文。
- 回覆不進首頁 timeline。刪除時 fanout 移除作者自己的副本，追蹤者首頁的副本在讀取時略過。

### Timeline
- `services/timeline` 有兩個執行檔：`cmd/timeline`（讀取 API）與 `cmd/fanout`（事件 worker），共用 `internal/store`（Redis）。
  映像各自建置：`twitterlike/timeline`、`twitterlike/fanout`。
- Redis：`tl:home:{user}`（首頁，保留 800 則）、`tl:user:{author}`（作者近期貼文，保留 200 則）。
  只存貼文 ID；score 皆為 0、成員為 19 位數補零 ID，以 BYLEX 排序與分頁（Snowflake ID 超過 float64 精度）。
- fanout：`TweetCreated` → 寫作者近期貼文與自己的首頁，再推給追蹤者（追蹤者數 >= `CELEBRITY_FOLLOWER_THRESHOLD` 的大帳號不推）；
  `UserFollowed` → 回填對方近期 50 則；`UserUnfollowed` → 移除；`UserDeleted` → 刪除該使用者的資料。
- timeline 讀取：首頁 + 追蹤中的大帳號近期貼文（graph `ListPopularFollowing`）合併去重 →
  向 tweet、user 批次取資料，略過已刪除的貼文或作者。graph 故障時降級為只回傳已推送內容。
- `CELEBRITY_FOLLOWER_THRESHOLD`（預設 10000）在 timeline 與 fanout 必須設定相同。
- Redis 資料遺失時首頁會變空，目前沒有自動重建（之後可由 tweet 的作者貼文列表重建）。
