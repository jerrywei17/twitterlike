// tweet 服務：發文與讀取貼文。定期為已結束的投票發出 PollEnded。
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

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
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
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	NodeID        int64  `env:"NODE_ID" envDefault:"0"`             // Snowflake 節點編號，每個執行個體唯一
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"` // 本機開發用；正式環境由部署流程執行
	Kafka         kafkax.Config
	// 關閉時只寫 outbox 不送 Kafka（例如另外部署獨立的 relay）。
	OutboxRelay bool `env:"OUTBOX_RELAY_ENABLED" envDefault:"true"`
	// 消費 auth 事件（帳號刪除時刪除其貼文）與 graph 事件（封鎖關係）。
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"tweet"`
	// user 服務（解析 @提及）。
	UserURL string `env:"USER_URL,required"`
	// media 服務（確認貼文附加的圖片）。
	MediaURL string `env:"MEDIA_URL,required"`
	// 受保護帳號的貼文：確認讀者是否追蹤作者。
	GraphURL        string        `env:"GRAPH_URL,required"`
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
		cfg.ServiceName = "tweet"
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

	users := userv1connect.NewUserServiceClient(rpcclient.NewHTTPClient(cfg.UpstreamTimeout), cfg.UserURL, rpcclient.GRPC())
	media := mediav1connect.NewMediaServiceClient(rpcclient.NewHTTPClient(cfg.UpstreamTimeout), cfg.MediaURL, rpcclient.GRPC())
	// GetRelationships 回傳「目前使用者」的關係：以讀者身分呼叫。
	graph := graphv1connect.NewGraphServiceClient(rpcclient.NewHTTPClient(cfg.UpstreamTimeout), cfg.GraphURL, rpcclient.GRPC(),
		connect.WithInterceptors(authctx.Interceptor()))
	svc := service.New(pool, ids).WithUsers(users).WithMedia(media).WithGraph(graph)
	mux := http.NewServeMux()
	mux.Handle(tweetv1connect.NewTweetServiceHandler(
		handler.New(svc),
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
	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents, events.TopicGraphEvents},
		Handlers: events.Handlers(svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()
	g.Go(func() error { return cons.Run(ctx) })
	// 多個執行個體同時執行也不會重複發出（SKIP LOCKED）。
	g.Go(func() error { return svc.RunPollEndedNotifier(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{
			Addr:    cfg.HTTPAddr,
			Handler: mux,
			Ready:   []server.Check{pool.Ping},
		})
	})
	return g.Wait()
}
