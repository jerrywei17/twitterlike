// testboard 服務：記錄 API 回歸測試（backend/apitest）的結果，並以網頁顯示每個功能的完整 trace。
//
// 同一個連接埠提供三樣東西：
//   - TestboardService（Connect）：給 testboardctl 與 apitest harness 回報執行、功能、步驟
//   - POST /v1/traces（OTLP/HTTP）：各服務的 span；只保留屬於已登記功能的 trace
//   - 網頁：總覽、單次執行、功能的 trace 時間軸
//
// testboard 自己不輸出 span（它接收 span，避免自己的請求混進去）。
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1/testboardv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/otlp"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/web"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	// 網頁的對外網址，用來產生執行的連結。
	PublicURL string `env:"PUBLIC_URL" envDefault:"http://localhost:8091"`
	// 功能結束後仍接收它的 span 的時間（非同步處理與 exporter 的批次延遲）。
	SpanGrace time.Duration `env:"SPAN_GRACE" envDefault:"30s"`
	// 收到的 OTLP 請求另外轉送到這裡（例如本機的 Jaeger http://localhost:4318）；空字串表示不轉送。
	OTLPForwardEndpoint string `env:"OTLP_FORWARD_ENDPOINT"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load[Config]()
	if err != nil {
		return err
	}
	if cfg.ServiceName == "" {
		cfg.ServiceName = "testboard"
	}
	observability.NewLogger(cfg.ServiceName, cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxutil.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.MigrateOnBoot {
		if err := pgxutil.Migrate(ctx, pool, migrations.FS); err != nil {
			return err
		}
	}

	svc := service.New(pool, cfg.PublicURL, cfg.SpanGrace)
	mux := http.NewServeMux()
	mux.Handle(testboardv1connect.NewTestboardServiceHandler(handler.New(svc)))
	mux.Handle("POST "+otlp.Path, otlp.New(svc.IngestSpans, cfg.OTLPForwardEndpoint))
	web.New(svc).Register(mux)

	slog.InfoContext(ctx, "testboard", "url", cfg.PublicURL)
	return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping}})
}
