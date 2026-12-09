// Package events 處理 tweet 服務訂閱的事件。
package events

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/service"
)

const (
	TopicAuthEvents  = "auth.events.v1"
	TopicGraphEvents = "graph.events.v1"
)

// Handlers 回傳事件處理函式。清除使用者資料本身是冪等的，不需要 inbox 去重。
func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		string(proto.MessageName(&eventsv1.UserDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserDeleted: %w", err))
			}
			res, err := svc.DeleteAllByAuthor(ctx, ev.GetUserId())
			if err != nil {
				return err
			}
			slog.InfoContext(ctx, "purged deleted user", "user_id", ev.GetUserId(),
				"tweets", res.Tweets, "retweets_of_user", res.RetweetsOfUser, "likes", res.Likes, "bookmarks", res.Bookmarks)
			return nil
		},
		// 封鎖關係副本：同一封鎖者的事件依序到達，直接套用即可（重送時結果相同）。
		string(proto.MessageName(&eventsv1.UserBlocked{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserBlocked
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserBlocked: %w", err))
			}
			return svc.Block(ctx, ev.GetBlockerId(), ev.GetBlockedId())
		},
		string(proto.MessageName(&eventsv1.UserProtectionChanged{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserProtectionChanged
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserProtectionChanged: %w", err))
			}
			return svc.SetProtected(ctx, ev.GetUserId(), ev.GetProtected())
		},
		string(proto.MessageName(&eventsv1.AccountSuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountSuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode AccountSuspended: %w", err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), true)
		},
		string(proto.MessageName(&eventsv1.AccountUnsuspended{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.AccountUnsuspended
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode AccountUnsuspended: %w", err))
			}
			return svc.SetSuspended(ctx, ev.GetUserId(), false)
		},
		string(proto.MessageName(&eventsv1.UserUnblocked{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserUnblocked
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserUnblocked: %w", err))
			}
			return svc.Unblock(ctx, ev.GetBlockerId(), ev.GetBlockedId())
		},
	}
}
