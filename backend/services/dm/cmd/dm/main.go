// dm 服務：一對一私訊（對話、訊息、已讀狀態、收件匣即時更新）。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/dm/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	NodeID        int64  `env:"NODE_ID" envDefault:"0"` // Snowflake 節點編號，每個執行個體唯一
	Kafka         kafkax.Config
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"dm"`
	// 關閉時只寫 outbox 不送 Kafka（例如另外部署獨立的 relay）。
	OutboxRelay bool   `env:"OUTBOX_RELAY_ENABLED" envDefault:"true"`
	GraphURL    string `env:"GRAPH_URL,required"`
	UserURL     string `env:"USER_URL,required"`
	// media 服務（確認附加的圖片、取得圖片的簽章網址）。
	MediaURL        string        `env:"MEDIA_URL,required"`
	UpstreamTimeout time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"2s"`
	// WatchInbox 串流的最長時間（須小於 gateway 的 STREAM_TIMEOUT）與重新計算的最短間隔。
	WatchMaxDuration time.Duration `env:"WATCH_MAX_DURATION" envDefault:"4m"`
	WatchMinInterval time.Duration `env:"WATCH_MIN_INTERVAL" envDefault:"500ms"`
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
		cfg.ServiceName = "dm"
	}
	observability.NewLogger(cfg.ServiceName, cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := observability.SetupTracing(ctx, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer observability.ShutdownTracing(shutdownTracing)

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
	ids, err := idgen.New(cfg.NodeID)
	if err != nil {
		return fmt.Errorf("idgen: %w", err)
	}

	hc := rpcclient.NewHTTPClient(cfg.UpstreamTimeout)
	grpc := rpcclient.GRPC()
	// GetRelationships 回傳「目前使用者」的關係：以傳送者身分呼叫。
	asUser := connect.WithInterceptors(authctx.Interceptor())
	svc := service.New(pool, ids,
		graphv1connect.NewGraphServiceClient(hc, cfg.GraphURL, grpc, asUser),
		userv1connect.NewUserServiceClient(hc, cfg.UserURL, grpc),
	).WithMedia(mediav1connect.NewMediaServiceClient(hc, cfg.MediaURL, grpc))

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents, events.TopicGraphEvents},
		Handlers: events.Handlers(svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	listener := service.NewListener(pool)
	watch := live.WatchConfig{MaxDuration: cfg.WatchMaxDuration, MinInterval: cfg.WatchMinInterval}

	mux := http.NewServeMux()
	mux.Handle(dmv1connect.NewDirectMessageServiceHandler(
		handler.New(svc, listener, watch),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))

	g, ctx := errgroup.WithContext(ctx)
	if cfg.OutboxRelay {
		kafka, err := kafkax.NewClient(ctx, cfg.Kafka, cfg.ServiceName)
		if err != nil {
			return err
		}
		defer kafka.Close()
		relay := outbox.NewRelay(pool, kafka)
		g.Go(func() error { return relay.Run(ctx) })
	}
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error { return listener.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping}})
	})
	return g.Wait()
}
