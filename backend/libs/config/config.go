// Package config 從環境變數載入設定（12-factor）。
package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
)

// Load 依 struct tag（`env:"NAME"`）解析環境變數到 T。
func Load[T any]() (T, error) {
	cfg, err := env.ParseAs[T]()
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// Common 是每個服務都有的設定，請內嵌在服務自己的 Config 中。
type Common struct {
	ServiceName string `env:"SERVICE_NAME"`
	HTTPAddr    string `env:"HTTP_ADDR" envDefault:":8080"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat   string `env:"LOG_FORMAT" envDefault:"json"` // json | text
}
