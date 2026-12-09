// Package events 處理 graph 服務訂閱的事件。
package events

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/inbox"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/service"
)

const (
	ConsumerName    = "graph"
	TopicAuthEvents = "auth.events.v1"
)

func Handlers(pool *pgxpool.Pool, svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		name(&eventsv1.UserRegistered{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserRegistered
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserRegistered: %w", err))
			}
			_, err := inbox.Process(ctx, pool, ConsumerName, e.ID, func(tx pgx.Tx) error {
				return svc.RegisterUser(ctx, tx, ev.GetUserId())
			})
			return err
		},
		name(&eventsv1.UserDeleted{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserDeleted: %w", err))
			}
			// 先寫墓碑並 commit（等進行中的追蹤寫入結束），再刪除關係。
			if err := svc.BuryUser(ctx, ev.GetUserId()); err != nil {
				return err
			}
			_, err := inbox.Process(ctx, pool, ConsumerName, e.ID, func(tx pgx.Tx) error {
				return svc.DeleteUser(ctx, tx, ev.GetUserId())
			})
			return err
		},
		name(&eventsv1.AccountSuspended{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountSuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode AccountSuspended: %w", err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), true)
		},
		name(&eventsv1.AccountUnsuspended{}): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountUnsuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode AccountUnsuspended: %w", err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), false)
		},
	}
}

func name(m proto.Message) string { return string(proto.MessageName(m)) }
