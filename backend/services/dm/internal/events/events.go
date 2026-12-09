// Package events 處理其他服務的事件：帳號刪除時刪除他參與的所有對話；維護停權帳號與靜音關係的副本。
// 封鎖不刪除訊息（解除封鎖後仍可看到過去的對話），只在傳送時檢查。
package events

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/service"
)

const (
	TopicAuthEvents  = "auth.events.v1"
	TopicGraphEvents = "graph.events.v1"
)

func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		string(proto.MessageName(&eventsv1.UserDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.DeleteUser(ctx, ev.GetUserId())
		},
		string(proto.MessageName(&eventsv1.AccountSuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountSuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), true)
		},
		string(proto.MessageName(&eventsv1.AccountUnsuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountUnsuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), false)
		},
		string(proto.MessageName(&eventsv1.UserMuted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserMuted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.SetMuted(ctx, ev.GetMuterId(), ev.GetMutedId(), true)
		},
		string(proto.MessageName(&eventsv1.UserUnmuted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserUnmuted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.SetMuted(ctx, ev.GetMuterId(), ev.GetMutedId(), false)
		},
	}
}
