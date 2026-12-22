// timeline 服務：首頁 timeline 讀取（Redis + 向 graph、tweet、user 取資料）。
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

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1/timelinev1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/redisx"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type Config struct {
	config.Common
	Redis    redisx.Config
	GraphURL string `env:"GRAPH_URL,required"`
	TweetURL string `env:"TWEET_URL,required"`
	UserURL  string `env:"USER_URL,required"`
	// 追蹤者數 >= 此值的帳號不推送，讀取時合併。須與 fanout 設定相同。
	CelebrityThreshold int64         `env:"CELEBRITY_FOLLOWER_THRESHOLD" envDefault:"10000"`
	UpstreamTimeout    time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"2s"`
	// WatchHomeTimeline 串流的最長時間（須小於 gateway 的 STREAM_TIMEOUT）與重新計算的最短間隔（大帳號發文時保護 tweet、user）。
	WatchMaxDuration time.Duration `env:"WATCH_MAX_DURATION" envDefault:"4m"`
	WatchMinInterval time.Duration `env:"WATCH_MIN_INTERVAL" envDefault:"3s"`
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
		cfg.ServiceName = "timeline"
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
	grpc := rpcclient.GRPC()
	// 把目前使用者轉傳給 tweet（liked / retweeted 依讀者而定）。
	asViewer := connect.WithInterceptors(authctx.Interceptor())
	st := store.New(rdb)
	graph := graphv1connect.NewGraphServiceClient(hc, cfg.GraphURL, grpc)
	tweets := tweetv1connect.NewTweetServiceClient(hc, cfg.TweetURL, grpc, asViewer)
	svc := service.New(
		st, graph, tweets,
		userv1connect.NewUserServiceClient(hc, cfg.UserURL, grpc),
		rebuild.New(st, tweets, graph),
		cfg.CelebrityThreshold,
	).WithLists(listv1connect.NewListServiceClient(hc, cfg.GraphURL, grpc, asViewer))

	sub := store.NewSubscriber(ctx, rdb)
	watch := live.WatchConfig{MaxDuration: cfg.WatchMaxDuration, MinInterval: cfg.WatchMinInterval}

	mux := http.NewServeMux()
	mux.Handle(timelinev1connect.NewTimelineServiceHandler(
		handler.New(svc, sub, watch),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return sub.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{
			Addr:    cfg.HTTPAddr,
			Handler: mux,
			Ready:   []server.Check{func(ctx context.Context) error { return rdb.Ping(ctx).Err() }},
		})
	})
	return g.Wait()
}
