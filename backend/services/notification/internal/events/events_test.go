package events

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	notificationv1 "github.com/twitterlike/backend/gen/twitterlike/notification/v1"
	tweetv1 "github.com/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/twitterlike/backend/libs/consumer"
	"github.com/twitterlike/backend/libs/testutil/pgtest"
	"github.com/twitterlike/backend/services/notification/internal/service"
	"github.com/twitterlike/backend/services/notification/migrations"
)

// fakes：所有使用者與貼文都存在，除非列在 missing 中。
type fakes struct{ missingUsers, missingTweets map[int64]bool }

func (f *fakes) BatchGetTweets(_ context.Context, r *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	var out []*tweetv1.Tweet
	for _, id := range r.GetIds() {
		if !f.missingTweets[id] {
			out = append(out, &tweetv1.Tweet{Id: id})
		}
	}
	return &tweetv1.BatchGetTweetsResponse{Tweets: out}, nil
}

func (f *fakes) BatchGetProfiles(_ context.Context, r *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error) {
	var out []*userv1.Profile
	for _, id := range r.GetUserIds() {
		if !f.missingUsers[id] {
			out = append(out, &userv1.Profile{UserId: id})
		}
	}
	return &userv1.BatchGetProfilesResponse{Profiles: out}, nil
}

type summary struct {
	Type  notificationv1.NotificationType
	Actor int64
	Tweet int64
	Read  bool
}

const (
	follow  = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW
	like    = notificationv1.NotificationType_NOTIFICATION_TYPE_LIKE
	retweet = notificationv1.NotificationType_NOTIFICATION_TYPE_RETWEET
	reply   = notificationv1.NotificationType_NOTIFICATION_TYPE_REPLY
)

func TestNotifications(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	f := &fakes{missingUsers: map[int64]bool{}, missingTweets: map[int64]bool{}}
	svc := service.New(pool, f, f)
	hs := Handlers(svc)
	ctx := context.Background()
	var nextID int64 = 1000
	handle := func(m proto.Message) {
		t.Helper()
		b, _ := proto.Marshal(m)
		e := consumer.Event{Type: string(proto.MessageName(m)), Payload: b}
		if err := hs[e.Type](ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	id := func() int64 { nextID++; return nextID }
	now := timestamppb.Now()
	list := func(user int64) []summary {
		t.Helper()
		p, err := svc.List(ctx, user, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []summary
		for _, n := range p.Notifications {
			out = append(out, summary{n.GetType(), n.GetActor().GetUserId(), n.GetTweet().GetId(), n.GetRead()})
		}
		return out
	}
	equal := func(got []summary, want ...summary) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
	}

	// 使用者 1 的貼文 100；2 追蹤、按讚（兩次）、轉推、回覆；1 對自己按讚不通知
	handle(&eventsv1.UserFollowed{EventId: id(), FollowerId: 2, FolloweeId: 1, CreateTime: now})
	handle(&eventsv1.TweetLiked{EventId: id(), TweetId: 100, TweetAuthorId: 1, UserId: 2, CreateTime: now})
	dupLike := &eventsv1.TweetLiked{EventId: id(), TweetId: 100, TweetAuthorId: 1, UserId: 2, CreateTime: now}
	handle(dupLike)
	handle(dupLike) // 重送
	handle(&eventsv1.TweetLiked{EventId: id(), TweetId: 100, TweetAuthorId: 1, UserId: 1, CreateTime: now})
	handle(&eventsv1.TweetCreated{EventId: id(), TweetId: 200, AuthorId: 2, RetweetOfTweetId: 100, RetweetOfUserId: 1, CreateTime: now})
	handle(&eventsv1.TweetCreated{EventId: id(), TweetId: 300, AuthorId: 2, InReplyToTweetId: 100, InReplyToUserId: 1, CreateTime: now})
	handle(&eventsv1.TweetCreated{EventId: id(), TweetId: 301, AuthorId: 1, InReplyToTweetId: 300, InReplyToUserId: 2, CreateTime: now})
	handle(&eventsv1.TweetCreated{EventId: id(), TweetId: 400, AuthorId: 2, CreateTime: now}) // 一般貼文不通知

	equal(list(1), summary{reply, 2, 300, false}, summary{retweet, 2, 100, false}, summary{like, 2, 100, false}, summary{follow, 2, 0, false})
	equal(list(2), summary{reply, 1, 301, false})
	if n, _ := svc.UnreadCount(ctx, 1); n != 4 {
		t.Errorf("unread = %d, want 4", n)
	}

	// 已讀：標到第二新的那則，再全部
	p, _ := svc.List(ctx, 1, 0, "")
	if err := svc.MarkRead(ctx, 1, p.Notifications[1].GetId()); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.UnreadCount(ctx, 1); n != 1 {
		t.Errorf("unread after partial = %d, want 1", n)
	}
	_ = svc.MarkRead(ctx, 1, p.Notifications[3].GetId()) // 不會倒退
	if n, _ := svc.UnreadCount(ctx, 1); n != 1 {
		t.Errorf("read position moved backwards: unread = %d", n)
	}
	_ = svc.MarkRead(ctx, 1, 0)
	if n, _ := svc.UnreadCount(ctx, 1); n != 0 {
		t.Errorf("unread after all = %d", n)
	}

	// 撤回：取消追蹤、取消按讚、取消轉推（刪除轉推列）、刪除回覆
	handle(&eventsv1.UserUnfollowed{EventId: id(), FollowerId: 2, FolloweeId: 1})
	handle(&eventsv1.TweetUnliked{EventId: id(), TweetId: 100, TweetAuthorId: 1, UserId: 2})
	handle(&eventsv1.TweetDeleted{EventId: id(), TweetId: 200, AuthorId: 2})
	equal(list(1), summary{reply, 2, 300, true})
	handle(&eventsv1.TweetDeleted{EventId: id(), TweetId: 300, AuthorId: 2})
	equal(list(1))

	// 刪除原文：以它為對象的通知一併移除
	handle(&eventsv1.TweetLiked{EventId: id(), TweetId: 500, TweetAuthorId: 1, UserId: 3, CreateTime: now})
	handle(&eventsv1.TweetDeleted{EventId: id(), TweetId: 500, AuthorId: 1})
	equal(list(1))

	// 行為者已刪除（profile 不存在）時列表略過；帳號刪除事件清除並阻擋晚到的事件
	handle(&eventsv1.UserFollowed{EventId: id(), FollowerId: 4, FolloweeId: 1, CreateTime: now})
	f.missingUsers[4] = true
	equal(list(1))
	handle(&eventsv1.UserDeleted{EventId: id(), UserId: 4})
	handle(&eventsv1.TweetLiked{EventId: id(), TweetId: 600, TweetAuthorId: 1, UserId: 4, CreateTime: now}) // 晚到
	var left int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE actor_id = 4 OR recipient_id = 4`).Scan(&left)
	if left != 0 {
		t.Errorf("notifications of deleted user left: %d", left)
	}
	handle(&eventsv1.UserDeleted{EventId: id(), UserId: 2})
	equal(list(2))
}

func TestPagination(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	f := &fakes{missingUsers: map[int64]bool{}, missingTweets: map[int64]bool{}}
	svc := service.New(pool, f, f)
	ctx := context.Background()
	for i := range int64(5) {
		_ = svc.Notify(ctx, service.Event{ID: 10 + i, Recipient: 1, Type: like, Actor: 2, TweetID: 100 + i})
	}
	p1, _ := svc.List(ctx, 1, 3, "")
	p2, err := svc.List(ctx, 1, 3, p1.NextPageToken)
	if err != nil || len(p1.Notifications) != 3 || len(p2.Notifications) != 2 || p2.NextPageToken != "" ||
		p1.Notifications[0].GetId() != 14 || p2.Notifications[1].GetId() != 10 {
		t.Fatalf("p1=%v p2=%v err=%v", p1.Notifications, p2.Notifications, err)
	}
	if _, err := svc.List(ctx, 1, 0, "junk"); err == nil {
		t.Error("bad token accepted")
	}
}
