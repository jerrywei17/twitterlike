// Package events 把其他服務的事件轉成通知。所有操作都是冪等的（通知 ID 即事件 ID），不需要 inbox 去重。
// 封鎖／靜音事件依封鎖者分區、依序到達，直接套用即可。
package events

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/service"
)

const (
	TopicAuthEvents       = "auth.events.v1"
	TopicGraphEvents      = "graph.events.v1"
	TopicTweetEvents      = "tweet.events.v1"
	TopicModerationEvents = "moderation.events.v1"
)

const (
	typeFollow           = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW
	typeFollowRequest    = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW_REQUEST
	typeRequestAccepted  = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW_REQUEST_ACCEPTED
	typeListMemberAdded  = notificationv1.NotificationType_NOTIFICATION_TYPE_LIST_MEMBER_ADDED
	typePollEnded        = notificationv1.NotificationType_NOTIFICATION_TYPE_POLL_ENDED
	typeReportResolved   = notificationv1.NotificationType_NOTIFICATION_TYPE_REPORT_RESOLVED
	typeModerationAction = notificationv1.NotificationType_NOTIFICATION_TYPE_MODERATION_ACTION
)

func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		// 核准追蹤請求：請求的通知換成通知請求者「已核准」（被追蹤的人自己核准的，不再通知他「追蹤了你」）
		name(&eventsv1.UserFollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserFollowed) error {
			if ev.GetFromRequest() {
				if err := svc.Retract(ctx, ev.GetFolloweeId(), typeFollowRequest, ev.GetFollowerId(), 0); err != nil {
					return err
				}
				return svc.Notify(ctx, service.Event{
					ID: ev.GetEventId(), Recipient: ev.GetFollowerId(), Type: typeRequestAccepted,
					Actor: ev.GetFolloweeId(), Time: ev.GetCreateTime().AsTime(),
				})
			}
			return svc.Notify(ctx, service.Event{
				ID: ev.GetEventId(), Recipient: ev.GetFolloweeId(), Type: typeFollow,
				Actor: ev.GetFollowerId(), Time: ev.GetCreateTime().AsTime(),
			})
		}),
		name(&eventsv1.FollowRequested{}): decode(func(ctx context.Context, ev *eventsv1.FollowRequested) error {
			return svc.Notify(ctx, service.Event{
				ID: ev.GetEventId(), Recipient: ev.GetTargetId(), Type: typeFollowRequest,
				Actor: ev.GetRequesterId(), Time: ev.GetCreateTime().AsTime(),
			})
		}),
		name(&eventsv1.FollowRequestRemoved{}): decode(func(ctx context.Context, ev *eventsv1.FollowRequestRemoved) error {
			return svc.Retract(ctx, ev.GetTargetId(), typeFollowRequest, ev.GetRequesterId(), 0)
		}),
		// 只通知公開列表
		name(&eventsv1.ListMemberAdded{}): decode(func(ctx context.Context, ev *eventsv1.ListMemberAdded) error {
			if ev.GetPrivate() {
				return nil
			}
			return svc.Notify(ctx, service.Event{
				ID: ev.GetEventId(), Recipient: ev.GetUserId(), Type: typeListMemberAdded,
				Actor: ev.GetOwnerId(), SubjectID: ev.GetListId(), Time: ev.GetCreateTime().AsTime(),
			})
		}),
		name(&eventsv1.ListMemberRemoved{}): decode(func(ctx context.Context, ev *eventsv1.ListMemberRemoved) error {
			return svc.RetractSubject(ctx, ev.GetUserId(), typeListMemberAdded, ev.GetOwnerId(), 0, ev.GetListId())
		}),
		name(&eventsv1.ListDeleted{}): decode(func(ctx context.Context, ev *eventsv1.ListDeleted) error {
			return svc.RetractList(ctx, ev.GetListId())
		}),
		name(&eventsv1.ListPrivacyChanged{}): decode(func(ctx context.Context, ev *eventsv1.ListPrivacyChanged) error {
			if !ev.GetPrivate() {
				return nil
			}
			return svc.RetractList(ctx, ev.GetListId())
		}),
		// 投票結束：作者與投票者（分批事件時作者的通知以去重保證只有一則）
		name(&eventsv1.PollEnded{}): decode(func(ctx context.Context, ev *eventsv1.PollEnded) error {
			base := service.Event{
				ID: ev.GetEventId(), Type: typePollEnded, Actor: ev.GetAuthorId(), TweetID: ev.GetTweetId(), Time: ev.GetEndTime().AsTime(),
			}
			author := base
			author.Recipient, author.AllowSelf = ev.GetAuthorId(), true
			if err := svc.Notify(ctx, author); err != nil {
				return err
			}
			for _, uid := range ev.GetVoterIds() {
				e := base
				e.Recipient = uid
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			return nil
		}),
		// 檢舉結果：檢舉者都會收到；被檢舉者只在被處置時收到（同一案件的分批事件以去重保證只有一則）
		name(&eventsv1.ReportCaseResolved{}): decode(func(ctx context.Context, ev *eventsv1.ReportCaseResolved) error {
			mod := &service.Moderation{
				Action: ev.GetAction(), AboutTweet: ev.GetTweetId() != 0, AboutDirectMessage: ev.GetDirectMessageId() != 0, TweetText: ev.GetTweetText(),
			}
			base := service.Event{ID: ev.GetEventId(), SubjectID: ev.GetCaseId(), Moderation: mod, Time: ev.GetResolveTime().AsTime()}
			if ev.GetNotifySubject() {
				e := base
				e.Recipient, e.Type = ev.GetUserId(), typeModerationAction
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			for _, uid := range ev.GetReporterIds() {
				e := base
				e.Recipient, e.Type = uid, typeReportResolved
				if err := svc.Notify(ctx, e); err != nil {
					return err
				}
			}
			return nil
		}),
		name(&eventsv1.UserUnfollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserUnfollowed) error {
			return svc.Retract(ctx, ev.GetFolloweeId(), typeFollow, ev.GetFollowerId(), 0)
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
		// 編輯貼文：通知新增的提及，撤回移除的提及
		name(&eventsv1.TweetEdited{}): decode(func(ctx context.Context, ev *eventsv1.TweetEdited) error {
			for _, uid := range ev.GetRemovedMentionedUserIds() {
				if err := svc.Retract(ctx, uid, notificationv1.NotificationType_NOTIFICATION_TYPE_MENTION, ev.GetAuthorId(), ev.GetTweetId()); err != nil {
					return err
				}
			}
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
