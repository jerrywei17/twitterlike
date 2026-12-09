// Package events 處理 media 服務訂閱的事件。
package events

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/service"
)

const (
	TopicAuthEvents  = "auth.events.v1"
	TopicDMEvents    = "dm.events.v1"
	TopicTweetEvents = "tweet.events.v1"
	TopicUserEvents  = "user.events.v1"
)

// Handlers 回傳事件類型 → 處理函式。每個處理都可重複執行，不需另外去重。
func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		string(proto.MessageName(&eventsv1.UserDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode UserDeleted: %w", err))
			}
			n, err := svc.PurgeUser(ctx, ev.GetUserId())
			if err != nil {
				return err
			}
			slog.InfoContext(ctx, "purged deleted user", "user_id", ev.GetUserId(), "media", n)
			return nil
		},
		string(proto.MessageName(&eventsv1.ProfileMediaReleased{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.ProfileMediaReleased
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode ProfileMediaReleased: %w", err))
			}
			_, err := svc.DeleteProfileMedia(ctx, ev.GetUserId(), ev.GetMediaId())
			return err
		},
		string(proto.MessageName(&eventsv1.TweetCreated{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.TweetCreated
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode TweetCreated: %w", err))
			}
			return svc.AttachToTweet(ctx, ev.GetAuthorId(), ev.GetTweetId(), ev.GetMediaIds())
		},
		// 編輯時新加入的媒體。移除的媒體仍屬於這則貼文（編輯紀錄），貼文刪除時才刪除。
		string(proto.MessageName(&eventsv1.TweetEdited{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.TweetEdited
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode TweetEdited: %w", err))
			}
			return svc.AttachToTweet(ctx, ev.GetAuthorId(), ev.GetTweetId(), ev.GetAddedMediaIds())
		},
		string(proto.MessageName(&eventsv1.DirectMessageSent{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.DirectMessageSent
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode DirectMessageSent: %w", err))
			}
			return svc.AttachToDirectMessage(ctx, ev.GetSenderId(), ev.GetRecipientId(), ev.GetGroupId(), ev.GetMessageId(), ev.GetMediaIds())
		},
		string(proto.MessageName(&eventsv1.DirectMessageGroupDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.DirectMessageGroupDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode DirectMessageGroupDeleted: %w", err))
			}
			n, err := svc.DeleteDirectMessageGroupMedia(ctx, ev.GetGroupId())
			if err != nil {
				return err
			}
			slog.InfoContext(ctx, "deleted group media", "group_id", ev.GetGroupId(), "media", n)
			return nil
		},
		string(proto.MessageName(&eventsv1.DirectMessageUnsent{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.DirectMessageUnsent
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode DirectMessageUnsent: %w", err))
			}
			_, err := svc.DeleteDirectMessageMedia(ctx, ev.GetSenderId(), ev.GetMessageId())
			return err
		},
		string(proto.MessageName(&eventsv1.TweetDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.TweetDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode TweetDeleted: %w", err))
			}
			_, err := svc.DeleteTweetMedia(ctx, ev.GetAuthorId(), ev.GetTweetId())
			return err
		},
	}
}
