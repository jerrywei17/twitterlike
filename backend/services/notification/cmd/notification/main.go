// notification 服務：由追蹤、按讚、轉推、回覆、追蹤請求、列表、投票結束與檢舉結果事件產生通知，提供列表、未讀數與已讀狀態。
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1/notificationv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/notification/migrations"
)

type Config struct {
	config.Common
	DatabaseURL     string `env:"DATABASE_URL,required"`
	MigrateOnBoot   bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	Kafka           kafkax.Config
	ConsumerGroup   string        `env:"KAFKA_CONSUMER_GROUP" envDefault:"notification"`
	TweetURL        string        `env:"TWEET_URL,required"`
	UserURL         string        `env:"USER_URL,required"`
	GraphURL        string        `env:"GRAPH_URL,required"`
	UpstreamTimeout time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"2s"`
	// WatchUnreadNotificationCount 串流的最長時間（須小於 gateway 的 STREAM_TIMEOUT）與重新計算的最短間隔。
	WatchMaxDuration time.Duration `env:"WATCH_MAX_DURATION" envDefault:"4m"`
	WatchMinInterval time.Duration `env:"WATCH_MIN_INTERVAL" envDefault:"1s"`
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
		cfg.ServiceName = "notification"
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

	hc := rpcclient.NewHTTPClient(cfg.UpstreamTimeout)
	grpc := rpcclient.GRPC()
	// 以收件者身分取貼文（liked / retweeted 依讀者而定）。
	asViewer := connect.WithInterceptors(authctx.Interceptor())
	svc := service.New(pool,
		tweetv1connect.NewTweetServiceClient(hc, cfg.TweetURL, grpc, asViewer),
		userv1connect.NewUserServiceClient(hc, cfg.UserURL, grpc),
	).WithLists(listv1connect.NewListServiceClient(hc, cfg.GraphURL, grpc))

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents, events.TopicGraphEvents, events.TopicTweetEvents, events.TopicModerationEvents},
		Handlers: events.Handlers(svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	listener := service.NewListener(pool)
	watch := live.WatchConfig{MaxDuration: cfg.WatchMaxDuration, MinInterval: cfg.WatchMinInterval}

	mux := http.NewServeMux()
	mux.Handle(notificationv1connect.NewNotificationServiceHandler(
		handler.New(svc, listener, watch),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error { return listener.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping}})
	})
	return g.Wait()
}
