// graph 服務：追蹤關係與追蹤數。消費 auth 事件維護使用者清單，以 outbox 發出追蹤事件。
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
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/inbox"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/graph/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	NodeID        int64  `env:"NODE_ID" envDefault:"0"`
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	Kafka         kafkax.Config
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"graph"`
	// 去重紀錄保留期，須長於 Kafka 事件保留期。
	InboxRetention time.Duration `env:"INBOX_RETENTION" envDefault:"336h"`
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
		cfg.ServiceName = "graph"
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
	svc := service.New(pool, ids)

	producer, err := kafkax.NewClient(ctx, cfg.Kafka, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer producer.Close()
	relay := outbox.NewRelay(pool, producer)

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents},
		Handlers: events.Handlers(pool, svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	mux := http.NewServeMux()
	mux.Handle(graphv1connect.NewGraphServiceHandler(
		handler.New(svc),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))
	mux.Handle(listv1connect.NewListServiceHandler(
		handler.NewLists(svc),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error { return relay.Run(ctx) })
	g.Go(func() error { return inboxCleanupLoop(ctx, pool, cfg.InboxRetention) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping}})
	})
	return g.Wait()
}

func inboxCleanupLoop(ctx context.Context, pool *pgxpool.Pool, retention time.Duration) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := inbox.Cleanup(ctx, pool, retention); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "inbox cleanup failed", "err", err)
		} else if n > 0 {
			slog.InfoContext(ctx, "inbox cleanup", "deleted", n)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
