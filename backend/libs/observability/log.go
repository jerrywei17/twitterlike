// Package observability 設定日誌（之後加上 OpenTelemetry trace / metrics）。
package observability

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// NewLogger 建立 slog logger 並設為預設 logger。format 為 "text" 時輸出人類可讀格式，其餘為 JSON。
func NewLogger(service, level, format string) *slog.Logger {
	return newLogger(os.Stdout, service, level, format)
}

func newLogger(w io.Writer, service, level, format string) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	var h slog.Handler
	if strings.EqualFold(format, "text") {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	logger := slog.New(h).With("service", service)
	slog.SetDefault(logger)
	return logger
}
