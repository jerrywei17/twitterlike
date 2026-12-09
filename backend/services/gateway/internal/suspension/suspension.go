// Package suspension 讓停權立即生效：gateway 消費 auth 的 AccountSuspended／AccountUnsuspended，
// 在自己的 Redis 記下停權中的使用者，驗證 access token 後再查這份名單。
//
// 停權時 auth 已撤銷 refresh token、也不再簽發新的 access token，所以只需擋下停權前簽發、
// 尚未過期的 access token：記錄保留到「停權時間＋access token 最長效期」即可自動過期。
package suspension

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
)

const TopicAuthEvents = "auth.events.v1"

// clockSkew 容許 auth 與 gateway 的時鐘誤差。
const clockSkew = time.Minute

type Store struct {
	rdb      *redis.Client
	tokenTTL time.Duration
	now      func() time.Time
}

// NewStore：tokenTTL 是 access token 的最長效期，須不小於 auth 的 ACCESS_TOKEN_TTL。
func NewStore(rdb *redis.Client, tokenTTL time.Duration) *Store {
	return &Store{rdb: rdb, tokenTTL: tokenTTL, now: time.Now}
}

func key(userID int64) string { return "susp:" + strconv.FormatInt(userID, 10) }

// IsSuspended 回報使用者是否停權中（停權前簽發的 access token 可能仍有效）。
func (s *Store) IsSuspended(ctx context.Context, userID int64) (bool, error) {
	n, err := s.rdb.Exists(ctx, key(userID)).Result()
	return n > 0, err
}

// Suspend 記錄 at 時停權；停權前簽發的 token 都已過期時不動作（例如重播舊事件）。
func (s *Store) Suspend(ctx context.Context, userID int64, at time.Time) error {
	ttl := at.Add(s.tokenTTL + clockSkew).Sub(s.now())
	if ttl <= 0 {
		return nil
	}
	return s.rdb.Set(ctx, key(userID), at.Unix(), ttl).Err()
}

// Unsuspend 移除停權記錄。
func (s *Store) Unsuspend(ctx context.Context, userID int64) error {
	return s.rdb.Del(ctx, key(userID)).Err()
}

// Handlers 是 auth 事件的處理函式；SET／DEL 可重複執行，不需另外去重。
func Handlers(s *Store) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		string(proto.MessageName(&eventsv1.AccountSuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountSuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return s.Suspend(ctx, ev.GetUserId(), ev.GetCreateTime().AsTime())
		},
		string(proto.MessageName(&eventsv1.AccountUnsuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountUnsuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return s.Unsuspend(ctx, ev.GetUserId())
		},
	}
}
