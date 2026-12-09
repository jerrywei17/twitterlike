// Package kafkax 提供 Kafka（franz-go）client 的共用設定。
package kafkax

import (
	"context"
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Config 請內嵌在服務的 Config 中。
type Config struct {
	Brokers []string `env:"KAFKA_BROKERS" envSeparator:"," envDefault:"localhost:9092"`
	// 本機開發用：produce 到不存在的 topic 時自動建立。正式環境由 infra 管理 topic。
	AutoCreateTopics bool `env:"KAFKA_AUTO_CREATE_TOPICS" envDefault:"false"`
}

// NewClient 建立 client。producer 預設為 idempotent、acks=all。
func NewClient(ctx context.Context, cfg Config, clientID string, opts ...kgo.Opt) (*kgo.Client, error) {
	base := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID(clientID),
		kgo.RequiredAcks(kgo.AllISRAcks()),
	}
	if cfg.AutoCreateTopics {
		base = append(base, kgo.AllowAutoTopicCreation())
	}
	cl, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("kafkax: new client: %w", err)
	}
	if err := cl.Ping(ctx); err != nil {
		cl.Close()
		return nil, fmt.Errorf("kafkax: ping %v: %w", cfg.Brokers, err)
	}
	return cl, nil
}
