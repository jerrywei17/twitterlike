// auth 服務：帳號憑證、access / refresh token 簽發與撤銷、JWKS。
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1/authv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/config"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/observability"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/server"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/google"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/handler"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/mailer"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/token"
	"github.com/jerrywei17/twitterlike/backend/services/auth/migrations"
)

type Config struct {
	config.Common
	DatabaseURL   string `env:"DATABASE_URL,required"`
	NodeID        int64  `env:"NODE_ID" envDefault:"0"`
	MigrateOnBoot bool   `env:"MIGRATE_ON_BOOT" envDefault:"false"`
	Kafka         kafkax.Config
	OutboxRelay   bool `env:"OUTBOX_RELAY_ENABLED" envDefault:"true"`

	// 簽章私鑰：base64（標準編碼）的 32 bytes Ed25519 seed。
	JWTSigningKey string `env:"JWT_SIGNING_KEY,required,unset"`
	JWTKeyID      string `env:"JWT_KEY_ID,required"`
	// 金鑰輪替用：舊公鑰，格式 "kid=base64公鑰,kid2=..."，只發布在 JWKS 不用來簽章。
	JWTPreviousPublicKeys string        `env:"JWT_PREVIOUS_PUBLIC_KEYS"`
	JWTIssuer             string        `env:"JWT_ISSUER" envDefault:"twitterlike-auth"`
	JWTAudience           string        `env:"JWT_AUDIENCE" envDefault:"twitterlike"`
	AccessTokenTTL        time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"15m"`
	RefreshTokenTTL       time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"720h"`

	// Google 登入：我們在 Google Cloud 建立的 OAuth client ID（Web、iOS、Android），逗號分隔。
	// 未設定時 Google 登入回傳 UNIMPLEMENTED。
	GoogleClientIDs []string `env:"GOOGLE_CLIENT_IDS" envSeparator:","`
	GoogleJWKSURL   string   `env:"GOOGLE_JWKS_URL"` // 測試用；預設為 Google 官方

	// 寄信：log（只寫日誌，本機開發用）或 smtp。
	MailMode       string `env:"MAIL_MODE" envDefault:"log"`
	MailFrom       string `env:"MAIL_FROM" envDefault:"twitterlike <no-reply@twitterlike.local>"`
	SMTPAddr       string `env:"SMTP_ADDR" envDefault:"localhost:1025"`
	SMTPUsername   string `env:"SMTP_USERNAME"`
	SMTPPassword   string `env:"SMTP_PASSWORD,unset"`
	SMTPRequireTLS bool   `env:"SMTP_REQUIRE_TLS" envDefault:"false"`

	// 重設密碼頁面（web），信中連結為 <url>?token=...
	PasswordResetURL string `env:"PASSWORD_RESET_URL" envDefault:"http://localhost:3000/reset-password"`
	// 註冊後超過此期限仍未驗證 email 的帳號會被刪除；0 表示不刪除。
	UnverifiedAccountTTL time.Duration `env:"UNVERIFIED_ACCOUNT_TTL" envDefault:"168h"`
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
		cfg.ServiceName = "auth"
	}
	observability.NewLogger(cfg.ServiceName, cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := observability.SetupTracing(ctx, cfg.ServiceName)
	if err != nil {
		return err
	}
	defer observability.ShutdownTracing(shutdownTracing)

	issuer, err := newIssuer(cfg)
	if err != nil {
		return err
	}
	jwks, err := issuer.JWKS()
	if err != nil {
		return err
	}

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
	svc, err := service.New(pool, ids, issuer, cfg.RefreshTokenTTL)
	if err != nil {
		return err
	}
	svc.WithPasswordResetURL(cfg.PasswordResetURL)
	switch cfg.MailMode {
	case "smtp":
		svc.WithMailer(&mailer.SMTP{
			Addr: cfg.SMTPAddr, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
			From: cfg.MailFrom, RequireTLS: cfg.SMTPRequireTLS,
		})
		slog.Info("mail: smtp", "addr", cfg.SMTPAddr)
	case "log":
		svc.WithMailer(mailer.Log{})
		slog.Warn("mail: log mode — emails are written to logs, not sent; do not use in production")
	default:
		return fmt.Errorf("MAIL_MODE must be log or smtp, got %q", cfg.MailMode)
	}
	if len(cfg.GoogleClientIDs) > 0 {
		gv, err := google.NewVerifier(ctx, cfg.GoogleClientIDs, cfg.GoogleJWKSURL)
		if err != nil {
			return err
		}
		svc.WithGoogle(gv)
		slog.Info("google sign-in enabled", "client_ids", len(cfg.GoogleClientIDs))
	}

	mux := http.NewServeMux()
	mux.Handle(authv1connect.NewAuthServiceHandler(
		handler.New(svc),
		connect.WithInterceptors(observability.RPCInterceptor(), authctx.Interceptor()),
	))
	mux.Handle("GET /.well-known/jwks.json", handler.JWKS(jwks))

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
	g.Go(func() error { return cleanupLoop(ctx, svc, cfg.UnverifiedAccountTTL) })
	g.Go(func() error {
		return server.Run(ctx, server.Options{
			Addr:    cfg.HTTPAddr,
			Handler: mux,
			Ready:   []server.Check{pool.Ping},
		})
	})
	return g.Wait()
}

func newIssuer(cfg Config) (*token.Issuer, error) {
	priv, err := token.ParseSeed(cfg.JWTSigningKey)
	if err != nil {
		return nil, err
	}
	var prev []token.PublicKey
	for _, item := range strings.Split(cfg.JWTPreviousPublicKeys, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		kid, b64, ok := strings.Cut(item, "=")
		pub, err := base64.StdEncoding.DecodeString(b64)
		if !ok || kid == "" || err != nil || len(pub) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("JWT_PREVIOUS_PUBLIC_KEYS: malformed entry %q", item)
		}
		prev = append(prev, token.PublicKey{ID: kid, Key: pub})
	}
	return token.NewIssuer(token.IssuerConfig{
		Signing:  token.Key{ID: cfg.JWTKeyID, PrivateKey: priv},
		Previous: prev,
		Issuer:   cfg.JWTIssuer,
		Audience: cfg.JWTAudience,
		TTL:      cfg.AccessTokenTTL,
	})
}

// cleanupLoop 每小時清理：過期的 refresh token、過期的重設密碼 token、逾期未驗證的帳號。
func cleanupLoop(ctx context.Context, svc *service.Service, unverifiedTTL time.Duration) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := svc.DeleteExpired(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "delete expired refresh tokens failed", "err", err)
		} else if n > 0 {
			slog.InfoContext(ctx, "deleted expired refresh tokens", "count", n)
		}
		if n, err := svc.DeleteExpiredPasswordResets(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "delete expired password resets failed", "err", err)
		} else if n > 0 {
			slog.InfoContext(ctx, "deleted expired password resets", "count", n)
		}
		if unverifiedTTL > 0 {
			if n, err := svc.DeleteExpiredUnverified(ctx, unverifiedTTL); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "delete unverified accounts failed", "err", err)
			} else if n > 0 {
				slog.InfoContext(ctx, "deleted unverified accounts", "count", n)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
