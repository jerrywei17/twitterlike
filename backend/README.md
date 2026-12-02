# twitterlike/backend

後端微服務 monorepo。整體架構與跨 repo 協作原則見 workspace repo（`twitterlike/workspace`）的 README。

技術棧與架構：[docs/tech-stack.md](docs/tech-stack.md)

## 結構
- `contracts/`：API 唯一定義來源（Protobuf），合併後打 tag `contracts/vX.Y.Z`
- `gen/`：`buf generate` 產物（commit 進 repo，勿手改）
- `services/`：各自獨立部署、各自的資料庫。目前已有：`tweet`
- `libs/`：基礎設施共用（config、log、idgen、authctx、server、pgxutil、kafkax、outbox、testutil），不放業務邏輯
- `deploy/Dockerfile`：所有服務共用（`--build-arg SERVICE=<name>`）

## 本機開發

需要：Go（版本見 `go.mod`）、[buf](https://buf.build)、Docker。
sqlc 與 protoc 外掛以 `go.mod` 的 `tool` 鎖定版本，不需另外安裝。

```bash
# 在 workspace 根目錄起基礎設施
docker compose up -d

# 在 backend/
make db-create      # 為每個服務建立獨立 database
make run-tweet      # 啟動 tweet 服務於 :8081（自動 migrate；outbox relay 把事件送進 Kafka）
make generate       # 改了 .proto 或 queries/*.sql 後重新產生
make test           # 含 testcontainers 整合測試（需要 Docker）
make test-short     # 只跑不需 Docker 的測試
```

試打 API（Connect 支援 HTTP/JSON）：

```bash
curl -XPOST localhost:8081/twitterlike.tweet.v1.TweetService/CreateTweet \
  -H 'Content-Type: application/json' -H 'X-Twitterlike-User-Id: 42' \
  -d '{"text":"hello"}'
```

`X-Twitterlike-User-Id` 正式環境由 gateway 驗證 JWT 後填入（見 `libs/authctx`）。
