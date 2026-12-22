// moderation 服務：檢舉與管理後台（處理案件：移除貼文、停權）。以 outbox 發出結案事件（moderation.events.v1）。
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

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1/authv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1/moderationv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/migrations"
)

type Config struct {
	config.Common
	DatabaseURL     string `env:"DATABASE_URL,required"`
	MigrateOnBoot   bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	NodeID          int64  `env:"NODE_ID" envDefault:"0"`
	Kafka           kafkax.Config
	ConsumerGroup   string        `env:"KAFKA_CONSUMER_GROUP" envDefault:"moderation"`
	AuthURL         string        `env:"AUTH_URL,required"`
	TweetURL        string        `env:"TWEET_URL,required"`
	UserURL         string        `env:"USER_URL,required"`
	DMURL           string        `env:"DM_URL,required"`
	UpstreamTimeout time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"2s"`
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
		cfg.ServiceName = "moderation"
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
	// 檢舉時以檢舉者身分取得貼文與私訊（看不到的不能檢舉）。
	asUser := connect.WithInterceptors(authctx.Interceptor())
	svc := service.New(pool, ids,
		tweetv1connect.NewTweetServiceClient(hc, cfg.TweetURL, grpc, asUser),
		userv1connect.NewUserServiceClient(hc, cfg.UserURL, grpc),
		authv1connect.NewAuthServiceClient(hc, cfg.AuthURL, grpc),
		dmv1connect.NewDirectMessageServiceClient(hc, cfg.DMURL, grpc, asUser),
	)

	producer, err := kafkax.NewClient(ctx, cfg.Kafka, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer producer.Close()
	relay := outbox.NewRelay(pool, producer)

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents},
		Handlers: events.Handlers(svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	mux := http.NewServeMux()
	mux.Handle(moderationv1connect.NewModerationServiceHandler(
		handler.New(svc),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error { return relay.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping}})
	})
	return g.Wait()
}
