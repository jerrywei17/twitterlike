// Package server 提供 HTTP 伺服器的共用啟動流程：h2c（讓 gRPC 協定可在明文 HTTP/2 上跑）、
// 健康檢查、收到 SIGINT/SIGTERM 時優雅關閉。
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Check 是 readiness 檢查，例如 pool.Ping。
type Check func(context.Context) error

// Options 設定伺服器。
type Options struct {
	Addr            string
	Handler         *http.ServeMux
	Ready           []Check
	ShutdownTimeout time.Duration // 預設 15s
}

// Run 啟動伺服器，直到 ctx 被取消後優雅關閉。
// 自動註冊 GET /healthz（liveness）與 GET /readyz（readiness）。
func Run(ctx context.Context, o Options) error {
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = 15 * time.Second
	}
	mux := o.Handler
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		for _, c := range o.Ready {
			if err := c(ctx); err != nil {
				slog.WarnContext(ctx, "readiness check failed", "err", err)
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})

	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	srv := &http.Server{
		Addr:              o.Addr,
		Handler:           mux,
		Protocols:         &protocols,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("http server listening", "addr", o.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), o.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("server: shutdown: %w", err)
	}
	return <-errCh
}
