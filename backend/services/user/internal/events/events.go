// Package events 處理 user 服務訂閱的事件。
package events

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/consumer"
	"github.com/twitterlike/backend/libs/inbox"
	"github.com/twitterlike/backend/services/user/internal/service"
)

const (
	ConsumerName    = "user"
	TopicAuthEvents = "auth.events.v1"
)

// Handlers 回傳事件類型 → 處理函式。每個事件都以 inbox 去重，並與資料變更在同一個交易。
func Handlers(pool *pgxpool.Pool, svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		name(&eventsv1.UserRegistered{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserRegistered
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserRegistered: %w", err))
			}
			_, err := inbox.Process(ctx, pool, ConsumerName, e.ID, func(tx pgx.Tx) error {
				var created time.Time // 未提供時由 service 使用目前時間（AsTime 對 nil 會回傳 1970 年）
				if ev.GetCreateTime() != nil {
					created = ev.GetCreateTime().AsTime()
				}
				return svc.CreateFromRegistration(ctx, tx, ev.GetUserId(), ev.GetDisplayName(), ev.GetAvatarUrl(), created)
			})
			return err
		},
		name(&eventsv1.UserDeleted{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserDeleted: %w", err))
			}
			_, err := inbox.Process(ctx, pool, ConsumerName, e.ID, func(tx pgx.Tx) error {
				return svc.DeleteUser(ctx, tx, ev.GetUserId())
			})
			return err
		},
	}
}

func name(m proto.Message) string { return string(proto.MessageName(m)) }
