// media 服務：使用者上傳的媒體（目前只有頭像）。客戶端以 presigned POST 直傳物件儲存，再由本服務處理。
// 消費 auth 事件，帳號刪除時清除其媒體。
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

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/events"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/storage"
	"github.com/jerrywei17/twitterlike/backend/services/media/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	NodeID        int64  `env:"NODE_ID" envDefault:"0"`             // Snowflake 節點編號，每個執行個體唯一
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"` // 本機開發用；正式環境由部署流程執行
	Kafka         kafkax.Config
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"media"`
	Storage       storage.Config
	// 本機開發用：啟動時建立 bucket、公開讀取與暫存檔清除規則。正式環境由基礎設施設定。
	EnsureBucket bool `env:"S3_ENSURE_BUCKET" envDefault:"false"`
	Media        service.Config
	// 建立後超過此時間仍未完成的上傳會被清除。
	PendingRetention time.Duration `env:"MEDIA_PENDING_RETENTION" envDefault:"24h"`
	// user 服務（確認頭像、封面是否仍在使用）。
	UserURL         string        `env:"USER_URL,required"`
	UpstreamTimeout time.Duration `env:"UPSTREAM_TIMEOUT" envDefault:"5s"`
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
		cfg.ServiceName = "media"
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

	st, err := storage.New(cfg.Storage, service.PublicPrefixes...)
	if err != nil {
		return err
	}
	if cfg.EnsureBucket {
		if err := st.EnsureBucket(ctx, service.UploadPrefix); err != nil {
			return err
		}
	}
	ids, err := idgen.New(cfg.NodeID)
	if err != nil {
		return fmt.Errorf("idgen: %w", err)
	}
	users := userv1connect.NewUserServiceClient(rpcclient.NewHTTPClient(cfg.UpstreamTimeout), cfg.UserURL, rpcclient.GRPC())
	svc := service.New(pool, ids, st, cfg.Media).WithProfiles(users)
	// 關閉時停止背景轉檔；中斷的轉檔逾時後會在客戶端再次呼叫 CompleteUpload 時重新開始
	defer svc.Close()
	if !svc.VideoEnabled() {
		slog.Warn("ffmpeg/ffprobe not found; video and GIF uploads are disabled")
	}

	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{events.TopicAuthEvents, events.TopicDMEvents, events.TopicTweetEvents, events.TopicUserEvents},
		Handlers: events.Handlers(svc),
	})
	if err != nil {
		return err
	}
	defer cons.Close()

	mux := http.NewServeMux()
	mux.Handle(mediav1connect.NewMediaServiceHandler(
		handler.New(svc),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error { return sweepLoop(ctx, svc, cfg.PendingRetention) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: []server.Check{pool.Ping, st.Ping}})
	})
	return g.Wait()
}

func sweepLoop(ctx context.Context, svc *service.Service, retention time.Duration) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		for {
			n, err := svc.SweepExpired(ctx, retention)
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "sweep expired uploads failed", "err", err)
			}
			if n > 0 {
				slog.InfoContext(ctx, "swept expired uploads", "deleted", n)
			}
			if err != nil || n == 0 {
				break
			}
		}
		for {
			r, err := svc.SweepUnusedProfileMedia(ctx, retention)
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "sweep unused profile media failed", "err", err)
			}
			if r.Confirmed+r.Deleted > 0 {
				slog.InfoContext(ctx, "swept profile media", "in_use", r.Confirmed, "deleted", r.Deleted, "skipped", r.Skipped)
			}
			if err != nil || r.Confirmed+r.Deleted == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
