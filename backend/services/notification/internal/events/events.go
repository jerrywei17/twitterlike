// Package events 把其他服務的事件轉成通知。所有操作都是冪等的（通知 ID 即事件 ID），不需要 inbox 去重。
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
			e := service.Event{ID: ev.GetEventId(), Actor: ev.GetAuthorId(), SourceTweetID: ev.GetTweetId(), Time: ev.GetCreateTime().AsTime()}
			switch {
			case ev.GetRetweetOfTweetId() != 0:
				e.Recipient, e.Type, e.TweetID = ev.GetRetweetOfUserId(), notificationv1.NotificationType_NOTIFICATION_TYPE_RETWEET, ev.GetRetweetOfTweetId()
			case ev.GetInReplyToTweetId() != 0:
				e.Recipient, e.Type, e.TweetID = ev.GetInReplyToUserId(), notificationv1.NotificationType_NOTIFICATION_TYPE_REPLY, ev.GetTweetId()
			default:
				return nil
			}
			return svc.Notify(ctx, e)
		}),
		// 刪除貼文：移除以它為對象（按讚、轉推、回覆本身）或由它產生（轉推列、回覆）的通知。
		name(&eventsv1.TweetDeleted{}): decode(func(ctx context.Context, ev *eventsv1.TweetDeleted) error {
			return svc.RetractTweet(ctx, ev.GetTweetId())
		}),
		name(&eventsv1.UserDeleted{}): decode(func(ctx context.Context, ev *eventsv1.UserDeleted) error {
			return svc.DeleteUser(ctx, ev.GetUserId())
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
