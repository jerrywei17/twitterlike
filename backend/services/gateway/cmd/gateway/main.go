// gateway：對外唯一入口。驗證 JWT、限流、只轉發開放的 RPC 到內部服務。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	connectcors "connectrpc.com/cors"
	"github.com/redis/go-redis/v9"
	"github.com/rs/cors"
	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/jwtauth"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/redisx"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/policy"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/proxy"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/ratelimit"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/suspension"
)

type Config struct {
	config.Common

	// 內部服務位址
	AuthURL         string `env:"AUTH_URL,required"`
	TweetURL        string `env:"TWEET_URL,required"`
	UserURL         string `env:"USER_URL,required"`
	GraphURL        string `env:"GRAPH_URL,required"`
	TimelineURL     string `env:"TIMELINE_URL,required"`
	NotificationURL string `env:"NOTIFICATION_URL,required"`
	MediaURL        string `env:"MEDIA_URL,required"`
	DMURL           string `env:"DM_URL,required"`
	ModerationURL   string `env:"MODERATION_URL,required"`

	// 預設為 AUTH_URL + /.well-known/jwks.json
	JWKSURL     string `env:"JWKS_URL"`
	JWTIssuer   string `env:"JWT_ISSUER" envDefault:"twitterlike-auth"`
	JWTAudience string `env:"JWT_AUDIENCE" envDefault:"twitterlike"`

	RedisAddr        string `env:"REDIS_ADDR" envDefault:"localhost:6379"`
	RedisPassword    string `env:"REDIS_PASSWORD,unset"`
	RedisDB          int    `env:"REDIS_DB" envDefault:"0"`
	RateLimitEnabled bool   `env:"RATE_LIMIT_ENABLED" envDefault:"true"`

	// 停權即時生效：消費 auth 事件，記錄在 Redis。
	Kafka         kafkax.Config
	ConsumerGroup string `env:"KAFKA_CONSUMER_GROUP" envDefault:"gateway"`
	// access token 的最長效期，須不小於 auth 的 ACCESS_TOKEN_TTL。
	AccessTokenTTL time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"15m"`

	// 前面可信任的代理層數（LB、ingress 各算一層）。本機直連為 0。
	TrustedProxyHops   int           `env:"TRUSTED_PROXY_HOPS" envDefault:"0"`
	CORSAllowedOrigins []string      `env:"CORS_ALLOWED_ORIGINS" envSeparator:","`
	MaxRequestBytes    int64         `env:"MAX_REQUEST_BYTES" envDefault:"1048576"`
	RequestTimeout     time.Duration `env:"REQUEST_TIMEOUT" envDefault:"30s"`
	// 串流 RPC 的逾時：須大於上游服務的 WATCH_MAX_DURATION（預設 4m），讓上游先正常結束。
	StreamTimeout time.Duration `env:"STREAM_TIMEOUT" envDefault:"5m"`

	// 沿用請求帶來的 W3C traceparent。只在呼叫端可信任時開啟（本機、test 環境的 API 回歸測試）；
	// 關閉時外部的 trace header 會被移除，每個請求由 gateway 開始新的 trace。
	TracingTrustIncoming bool `env:"TRACING_TRUST_INCOMING" envDefault:"false"`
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
		cfg.ServiceName = "gateway"
	}
	observability.NewLogger(cfg.ServiceName, cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := observability.SetupTracing(ctx, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer observability.ShutdownTracing(shutdownTracing)

	upstreams := map[string]*url.URL{}
	for name, raw := range map[string]string{
		policy.UpstreamAuth:         cfg.AuthURL,
		policy.UpstreamTweet:        cfg.TweetURL,
		policy.UpstreamUser:         cfg.UserURL,
		policy.UpstreamGraph:        cfg.GraphURL,
		policy.UpstreamTimeline:     cfg.TimelineURL,
		policy.UpstreamNotification: cfg.NotificationURL,
		policy.UpstreamMedia:        cfg.MediaURL,
		policy.UpstreamDM:           cfg.DMURL,
		policy.UpstreamModeration:   cfg.ModerationURL,
	} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("invalid upstream URL for %s: %q", name, raw)
		}
		upstreams[name] = u
	}

	if cfg.JWKSURL == "" {
		cfg.JWKSURL = strings.TrimRight(cfg.AuthURL, "/") + "/.well-known/jwks.json"
	}
	verifier := jwtauth.NewVerifier(jwtauth.Config{
		JWKSURL:  cfg.JWKSURL,
		Issuer:   cfg.JWTIssuer,
		Audience: cfg.JWTAudience,
	})

	ready := []server.Check{verifier.Check}
	pcfg := proxy.Config{
		Routes:           policy.Routes(),
		Upstreams:        upstreams,
		Verifier:         verifier,
		TrustedProxyHops: cfg.TrustedProxyHops,
		MaxRequestBytes:  cfg.MaxRequestBytes,
		RequestTimeout:   cfg.RequestTimeout,
		Streams:          policy.Streams(),
		StreamTimeout:    cfg.StreamTimeout,

		TrustIncomingTrace: cfg.TracingTrustIncoming,
	}
	// Redis 故障時限流與停權檢查都會放行（fail open），因此不列入 readiness。
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPassword, DB: cfg.RedisDB})
	redisx.Instrument(rdb)
	defer func() { _ = rdb.Close() }()
	if cfg.RateLimitEnabled {
		pcfg.Limiter = ratelimit.NewRedis(rdb, ratelimit.DefaultLimits)
	}
	suspensions := suspension.NewStore(rdb, cfg.AccessTokenTTL)
	pcfg.Suspensions = suspensions
	cons, err := consumer.New(ctx, cfg.Kafka, cfg.ServiceName, consumer.Config{
		Group:    cfg.ConsumerGroup,
		Topics:   []string{suspension.TopicAuthEvents},
		Handlers: suspension.Handlers(suspensions),
	})
	if err != nil {
		return err
	}
	defer cons.Close()
	h, err := proxy.New(pcfg)
	if err != nil {
		return err
	}

	var handler http.Handler = h
	if len(cfg.CORSAllowedOrigins) > 0 {
		handler = cors.New(cors.Options{
			AllowedOrigins: cfg.CORSAllowedOrigins,
			AllowedMethods: connectcors.AllowedMethods(),
			AllowedHeaders: append(connectcors.AllowedHeaders(), "Authorization", "X-Request-Id"),
			ExposedHeaders: append(connectcors.ExposedHeaders(), "X-Request-Id", "Retry-After"),
			MaxAge:         7200,
		}).Handler(h)
	}
	mux := http.NewServeMux()
	mux.Handle("/", handler)

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return verifier.Run(ctx) })
	g.Go(func() error { return cons.Run(ctx) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{Addr: cfg.HTTPAddr, Handler: mux, Ready: ready})
	})
	return g.Wait()
}
