// Package redisx 提供 Redis 連線設定。
package redisx

import "github.com/redis/go-redis/v9"

// Config 以環境變數設定 Redis 連線（嵌入服務的 Config 中）。
type Config struct {
	Addr     string `env:"REDIS_ADDR" envDefault:"localhost:6379"`
	Password string `env:"REDIS_PASSWORD,unset"`
	DB       int    `env:"REDIS_DB" envDefault:"0"`
}

func NewClient(cfg Config) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB})
}
