// fanout worker：消費發文、追蹤與帳號事件，把貼文推入追蹤者的 Redis timeline。
// 只提供健康檢查 HTTP 端點。
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/redisx"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/fanout"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type Config struct {
	config.Common
	Redis         redisx.Config
	Kafka         kafkax.Config
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"fanout"`
	GraphURL      string `env:"GRAPH_URL,required"`
	TweetURL      string `env:"TWEET_URL,required"`
	// 須與 timeline 設定相同。
	CelebrityThreshold int64         `env:"CELEBRITY_FOLLOWER_THRESHOLD" envDefault:"10000"`
	BackfillCount      int64         `env:"FOLLOW_BACKFILL_COUNT" envDefault:"50"`
	UpstreamTimeout    time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"5s"`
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
		cfg.ServiceName = "fanout"
	}
	observability.NewLogger(cfg.ServiceName, cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := observability.SetupTracing(ctx, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer observability.ShutdownTracing(shutdownTracing)

	rdb := redisx.NewClient(cfg.Redis)
	defer func() { _ = rdb.Close() }()

	hc := rpcclient.NewHTTPClient(cfg.UpstreamTimeout)
	graph := graphv1connect.NewGraphServiceClient(hc, cfg.GraphURL, rpcclient.GRPC())
	tweets := tweetv1connect.NewTweetServiceClient(hc, cfg.TweetURL, rpcclient.GRPC())
	st := store.New(rdb)
	f := fanout.New(st, graph, rebuild.New(st, tweets, graph), fanout.Config{
		CelebrityThreshold: cfg.CelebrityThreshold,
		BackfillCount:      cfg.BackfillCount,
	})

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{fanout.TopicTweetEvents, fanout.TopicGraphEvents, fanout.TopicAuthEvents},
		Handlers: fanout.Handlers(f),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{
			Addr:    cfg.HTTPAddr,
			Handler: http.NewServeMux(),
			Ready:   []server.Check{func(ctx context.Context) error { return rdb.Ping(ctx).Err() }},
		})
	})
	return g.Wait()
}
