// Package ratelimit 以 Redis（GCRA）實作分散式限流，所有 gateway 副本共用額度。
package ratelimit

import (
	"context"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"

	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/policy"
)

// DefaultLimits 是各類別的額度（每個 key）。
var DefaultLimits = map[policy.RateClass]redis_rate.Limit{
	policy.RateAuth:   redis_rate.PerMinute(10),
	policy.RateWrite:  redis_rate.PerMinute(60),
	policy.RateRead:   redis_rate.PerMinute(600),
	policy.RateTyping: redis_rate.PerMinute(30),
}

type Redis struct {
	l      *redis_rate.Limiter
	limits map[policy.RateClass]redis_rate.Limit
}

func NewRedis(rdb *redis.Client, limits map[policy.RateClass]redis_rate.Limit) *Redis {
	return &Redis{l: redis_rate.NewLimiter(rdb), limits: limits}
}

// Allow 消耗一次額度。未設定額度的類別一律放行。
func (r *Redis) Allow(ctx context.Context, class policy.RateClass, key string) (bool, time.Duration, error) {
	limit, ok := r.limits[class]
	if !ok {
		return true, 0, nil
	}
	res, err := r.l.Allow(ctx, "rl:"+string(class)+":"+key, limit)
	if err != nil {
		return false, 0, err
	}
	return res.Allowed > 0, res.RetryAfter, nil
}
