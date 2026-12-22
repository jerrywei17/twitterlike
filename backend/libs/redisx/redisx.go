// Package redisx 提供 Redis 連線設定。
package redisx

import (
	"log/slog"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
)

// Config 以環境變數設定 Redis 連線（嵌入服務的 Config 中）。
type Config struct {
	Addr     string `env:"REDIS_ADDR" envDefault:"localhost:6379"`
	Password string `env:"REDIS_PASSWORD,unset"`
	DB       int    `env:"REDIS_DB" envDefault:"0"`
}

// NewClient 建立 client；每個指令產生一個 span。
func NewClient(cfg Config) *redis.Client {
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB})
	Instrument(rdb)
	return rdb
}

// Instrument 為既有的 client 加上 tracing（不是由 NewClient 建立的 client 使用）。
func Instrument(rdb *redis.Client) {
	if err := redisotel.InstrumentTracing(rdb); err != nil {
		slog.Warn("redis tracing disabled", "err", err)
	}
}
