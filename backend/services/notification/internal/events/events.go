// Package events 把其他服務的事件轉成通知。所有操作都是冪等的（通知 ID 即事件 ID），不需要 inbox 去重。
// 封鎖／靜音事件依封鎖者分區、依序到達，直接套用即可。
package events

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	notificationv1 "github.com/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/twitterlike/backend/libs/consumer"
	"github.com/twitterlike/backend/services/notification/internal/service"
)

const (
	TopicAuthEvents  = "auth.events.v1"
	TopicGraphEvents = "graph.events.v1"
	TopicTweetEvents = "tweet.events.v1"
)

func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		name(&eventsv1.UserFollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserFollowed) error {
			return svc.Notify(ctx, service.Event{
				ID: ev.GetEventId(), Recipient: ev.GetFolloweeId(), Type: notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW,
				Actor: ev.GetFollowerId(), Time: ev.GetCreateTime().AsTime(),
			})
		}),
		name(&eventsv1.UserUnfollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserUnfollowed) error {
			return svc.Retract(ctx, ev.GetFolloweeId(), notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW, ev.GetFollowerId(), 0)
		}),
		name(&eventsv1.TweetLiked{}): decode(func(ctx context.Context, ev *eventsv1.TweetLiked) error {
			return svc.Notify(ctx, service.Event{
				ID: ev.GetEventId(), Recipient: ev.GetTweetAuthorId(), Type: notificationv1.NotificationType_NOTIFICATION_TYPE_LIKE,
				Actor: ev.GetUserId(), TweetID: ev.GetTweetId(), Time: ev.GetCreateTime().AsTime(),
			})
		}),
		name(&eventsv1.TweetUnliked{}): decode(func(ctx context.Context, ev *eventsv1.TweetUnliked) error {
			return svc.Retract(ctx, ev.GetTweetAuthorId(), notificationv1.NotificationType_NOTIFICATION_TYPE_LIKE, ev.GetUserId(), ev.GetTweetId())
		}),
		name(&eventsv1.TweetCreated{}): decode(func(ctx context.Context, ev *eventsv1.TweetCreated) error {
			base := service.Event{ID: ev.GetEventId(), Actor: ev.GetAuthorId(), SourceTweetID: ev.GetTweetId(), Time: ev.GetCreateTime().AsTime()}
			if ev.GetRetweetOfTweetId() != 0 {
				e := base
				e.Recipient, e.Type, e.TweetID = ev.GetRetweetOfUserId(), notificationv1.NotificationType_NOTIFICATION_TYPE_RETWEET, ev.GetRetweetOfTweetId()
				return svc.Notify(ctx, e)
			}
			if ev.GetInReplyToTweetId() != 0 {
				e := base
				e.Recipient, e.Type, e.TweetID = ev.GetInReplyToUserId(), notificationv1.NotificationType_NOTIFICATION_TYPE_REPLY, ev.GetTweetId()
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			if ev.GetQuotedTweetId() != 0 {
				e := base
				e.Recipient, e.Type, e.TweetID = ev.GetQuotedUserId(), notificationv1.NotificationType_NOTIFICATION_TYPE_QUOTE, ev.GetTweetId()
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			// 被回覆者、被引用者已收到 REPLY／QUOTE，不再重複通知提及。
			for _, uid := range ev.GetMentionedUserIds() {
				if uid == ev.GetInReplyToUserId() || uid == ev.GetQuotedUserId() {
					continue
				}
				e := base
				e.Recipient, e.Type, e.TweetID = uid, notificationv1.NotificationType_NOTIFICATION_TYPE_MENTION, ev.GetTweetId()
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			return nil
		}),
		// 編輯貼文：通知新增的提及（之前的提及通知保留）
		name(&eventsv1.TweetEdited{}): decode(func(ctx context.Context, ev *eventsv1.TweetEdited) error {
			for _, uid := range ev.GetNewlyMentionedUserIds() {
				if err := svc.Notify(ctx, service.Event{
					ID: ev.GetEventId(), Actor: ev.GetAuthorId(), SourceTweetID: ev.GetTweetId(), Time: ev.GetEditTime().AsTime(),
					Recipient: uid, Type: notificationv1.NotificationType_NOTIFICATION_TYPE_MENTION, TweetID: ev.GetTweetId(),
				}); err != nil {
					return err
				}
			}
			return nil
		}),
		// 刪除貼文：移除以它為對象（按讚、轉推、回覆本身）或由它產生（轉推列、回覆）的通知。
		name(&eventsv1.TweetDeleted{}): decode(func(ctx context.Context, ev *eventsv1.TweetDeleted) error {
			return svc.RetractTweet(ctx, ev.GetTweetId())
		}),
		name(&eventsv1.UserBlocked{}): decode(func(ctx context.Context, ev *eventsv1.UserBlocked) error {
			return svc.Block(ctx, ev.GetBlockerId(), ev.GetBlockedId())
		}),
		name(&eventsv1.UserUnblocked{}): decode(func(ctx context.Context, ev *eventsv1.UserUnblocked) error {
			return svc.Unblock(ctx, ev.GetBlockerId(), ev.GetBlockedId())
		}),
		name(&eventsv1.UserMuted{}): decode(func(ctx context.Context, ev *eventsv1.UserMuted) error {
			return svc.Mute(ctx, ev.GetMuterId(), ev.GetMutedId())
		}),
		name(&eventsv1.UserUnmuted{}): decode(func(ctx context.Context, ev *eventsv1.UserUnmuted) error {
			return svc.Unmute(ctx, ev.GetMuterId(), ev.GetMutedId())
		}),
		name(&eventsv1.UserDeleted{}): decode(func(ctx context.Context, ev *eventsv1.UserDeleted) error {
			return svc.DeleteUser(ctx, ev.GetUserId())
		}),
		name(&eventsv1.AccountSuspended{}): decode(func(ctx context.Context, ev *eventsv1.AccountSuspended) error {
			return svc.SetSuspended(ctx, ev.GetUserId(), true)
		}),
		name(&eventsv1.AccountUnsuspended{}): decode(func(ctx context.Context, ev *eventsv1.AccountUnsuspended) error {
			return svc.SetSuspended(ctx, ev.GetUserId(), false)
		}),
	}
}

func decode[T any, PT interface {
	*T
	proto.Message
}](fn func(context.Context, PT) error) consumer.Handler {
	return func(ctx context.Context, e consumer.Event) error {
		ev := PT(new(T))
		if err := proto.Unmarshal(e.Payload, ev); err != nil {
			return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
		}
		return fn(ctx, ev)
	}
}

func name(m proto.Message) string { return string(proto.MessageName(m)) }
