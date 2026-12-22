SERVICES := $(notdir $(wildcard services/*))

.PHONY: generate lint test test-short build docker db-create run-tweet run-auth run-user run-graph run-timeline run-fanout run-notification run-media run-dm run-moderation run-gateway run-testboard apitest check-generated authctl

## 程式碼產生（產物 commit 進 repo）
generate:
	buf generate
	@for s in $(SERVICES); do \
		if [ -f services/$$s/sqlc.yaml ]; then (cd services/$$s && go tool sqlc generate) || exit 1; fi; \
	done

## CI 用：重新產生後不應有 diff
check-generated: generate
	git diff --exit-code -- gen services

lint:
	buf lint
	go vet ./...
	go vet -tags apitest ./apitest/...

test:
	go test -race ./...

test-short:
	go test -short ./...

build:
	go build ./...

## 每個執行檔（services/<service>/cmd/<cmd>）一個映像 twitterlike/<cmd>
docker:
	@for d in $(wildcard services/*/cmd/*); do \
		s=$$(echo $$d | cut -d/ -f2); c=$$(basename $$d); \
		docker build --build-arg SERVICE=$$s --build-arg CMD=$$c -t twitterlike/$$c:dev -f deploy/Dockerfile . || exit 1; \
	done

## 在 workspace 的 Postgres 中為每個有資料庫的服務（有 migrations/）建立獨立 database
db-create:
	@for s in $(notdir $(patsubst %/migrations,%,$(wildcard services/*/migrations))); do \
		docker compose -p twitterlike exec -T postgres psql -U twitterlike -tc "SELECT 1 FROM pg_database WHERE datname='$$s'" | grep -q 1 || \
		docker compose -p twitterlike exec -T postgres psql -U twitterlike -c "CREATE DATABASE \"$$s\""; \
	done

# 本機 tracing（選用）：以 make run-<服務> TRACING=1 啟動，span 送到 testboard（make run-testboard），
# testboard 再轉送給 Jaeger（docker compose --profile tracing up -d jaeger，沒有啟動也無妨）。
# 只用 Jaeger、不跑 testboard 時：make run-<服務> TRACING=1 OTEL_ENDPOINT=http://localhost:4318
# 未設定 TRACING 時不輸出 span，但仍會傳遞 traceparent。
OTEL_ENDPOINT ?= http://localhost:8091
JAEGER_OTLP_ENDPOINT ?= http://localhost:4318
TRACE_ENV = $(if $(TRACING),OTEL_EXPORTER_OTLP_ENDPOINT=$(OTEL_ENDPOINT))
# API 回歸測試會建立很多使用者，跑 make apitest 時以 make run-gateway GATEWAY_RATE_LIMIT=false 啟動 gateway。
GATEWAY_RATE_LIMIT ?= true

run-tweet:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/tweet?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8081 KAFKA_AUTO_CREATE_TOPICS=true USER_URL=http://localhost:8083 MEDIA_URL=http://localhost:8088 GRAPH_URL=http://localhost:8084 \
	go run ./services/tweet/cmd/tweet

# 僅供本機開發的 JWT 簽章金鑰；正式環境的金鑰放在 Secret Manager，不可使用這把。
DEV_JWT_SIGNING_KEY := xlHVmPpN7kAwu0xS4lio0faty2I5G/zHHfZE0nAIV/Y=

run-auth:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/auth?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8082 KAFKA_AUTO_CREATE_TOPICS=true \
	JWT_SIGNING_KEY=$(DEV_JWT_SIGNING_KEY) JWT_KEY_ID=dev-1 MAIL_MODE=smtp SMTP_ADDR=localhost:1025 \
	go run ./services/auth/cmd/auth

run-moderation:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/moderation?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8090 KAFKA_AUTO_CREATE_TOPICS=true \
	AUTH_URL=http://localhost:8082 TWEET_URL=http://localhost:8081 USER_URL=http://localhost:8083 DM_URL=http://localhost:8089 \
	go run ./services/moderation/cmd/moderation

run-gateway:
	$(TRACE_ENV) AUTH_URL=http://localhost:8082 TWEET_URL=http://localhost:8081 USER_URL=http://localhost:8083 GRAPH_URL=http://localhost:8084 TIMELINE_URL=http://localhost:8085 NOTIFICATION_URL=http://localhost:8087 MEDIA_URL=http://localhost:8088 DM_URL=http://localhost:8089 MODERATION_URL=http://localhost:8090 \
	LOG_FORMAT=text HTTP_ADDR=:8080 CORS_ALLOWED_ORIGINS=http://localhost:3000 TRACING_TRUST_INCOMING=true RATE_LIMIT_ENABLED=$(GATEWAY_RATE_LIMIT) \
	go run ./services/gateway/cmd/gateway

run-testboard:
	DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/testboard?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8091 PUBLIC_URL=http://localhost:8091 \
	OTLP_FORWARD_ENDPOINT=$(JAEGER_OTLP_ENDPOINT) \
	go run ./services/testboard/cmd/testboard

## API 回歸測試（backend/apitest）：需要服務以 TRACING=1 啟動、gateway 關閉 rate limit、testboard 已啟動。
## 只跑部分功能：make apitest RUN=TestPost
apitest:
	go run ./services/testboard/cmd/testboardctl run -env local $(if $(RUN),-run '$(RUN)')

run-user:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/user?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8083 KAFKA_AUTO_CREATE_TOPICS=true MEDIA_URL=http://localhost:8088 \
	go run ./services/user/cmd/user

run-graph:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/graph?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8084 KAFKA_AUTO_CREATE_TOPICS=true \
	go run ./services/graph/cmd/graph

run-timeline:
	$(TRACE_ENV) LOG_FORMAT=text HTTP_ADDR=:8085 GRAPH_URL=http://localhost:8084 TWEET_URL=http://localhost:8081 USER_URL=http://localhost:8083 \
	go run ./services/timeline/cmd/timeline

run-fanout:
	$(TRACE_ENV) LOG_FORMAT=text HTTP_ADDR=:8086 GRAPH_URL=http://localhost:8084 TWEET_URL=http://localhost:8081 KAFKA_AUTO_CREATE_TOPICS=true \
	go run ./services/timeline/cmd/fanout

run-notification:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/notification?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8087 KAFKA_AUTO_CREATE_TOPICS=true \
	TWEET_URL=http://localhost:8081 USER_URL=http://localhost:8083 GRAPH_URL=http://localhost:8084 \
	go run ./services/notification/cmd/notification

run-dm:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/dm?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8089 KAFKA_AUTO_CREATE_TOPICS=true \
	GRAPH_URL=http://localhost:8084 USER_URL=http://localhost:8083 MEDIA_URL=http://localhost:8088 \
	go run ./services/dm/cmd/dm

# 物件儲存是 workspace compose 的 MinIO；S3_ENSURE_BUCKET 在啟動時建立 bucket 與公開讀取規則（僅本機）。
run-media:
	$(TRACE_ENV) DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/media?sslmode=disable \
	MIGRATE_ON_BOOT=true LOG_FORMAT=text HTTP_ADDR=:8088 KAFKA_AUTO_CREATE_TOPICS=true USER_URL=http://localhost:8083 \
	S3_ENDPOINT=http://localhost:9000 S3_ACCESS_KEY=minioadmin S3_SECRET_KEY=minioadmin S3_ENSURE_BUCKET=true \
	MEDIA_PUBLIC_BASE_URL=http://localhost:9000/media \
	go run ./services/media/cmd/media

# 指定／取消管理者：make authctl ARGS="admin grant someone@example.com"
authctl:
	DATABASE_URL=postgres://twitterlike:twitterlike@localhost:5432/auth?sslmode=disable \
	go run ./services/auth/cmd/authctl $(ARGS)
