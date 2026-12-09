package events

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	listv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1"
	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/notification/migrations"
)

// fakeLists：列表都存在；private 中的是私人列表，missing 中的不存在。
type fakeLists struct{ private, missing map[int64]bool }

func (f *fakeLists) BatchGetLists(_ context.Context, r *listv1.BatchGetListsRequest) (*listv1.BatchGetListsResponse, error) {
	var out []*listv1.List
	for _, id := range r.GetListIds() {
		if !f.missing[id] {
			out = append(out, &listv1.List{Id: id, Name: "list", Private: f.private[id]})
		}
	}
	return &listv1.BatchGetListsResponse{Lists: out}, nil
}

type item struct {
	Type    notificationv1.NotificationType
	Actor   int64
	Tweet   int64
	List    int64
	Action  modv1.ModerationAction
	Text    string
	OnTweet bool
	OnDM    bool
}

const (
	followRequest   = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW_REQUEST
	requestAccepted = notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW_REQUEST_ACCEPTED
	listAdded       = notificationv1.NotificationType_NOTIFICATION_TYPE_LIST_MEMBER_ADDED
	pollEnded       = notificationv1.NotificationType_NOTIFICATION_TYPE_POLL_ENDED
	reportResolved  = notificationv1.NotificationType_NOTIFICATION_TYPE_REPORT_RESOLVED
	modAction       = notificationv1.NotificationType_NOTIFICATION_TYPE_MODERATION_ACTION

	removeTweet = modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET
	dismiss     = modv1.ModerationAction_MODERATION_ACTION_DISMISS
	suspend     = modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER
)

func TestMoreNotificationTypes(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	f := &fakes{missingUsers: map[int64]bool{}, missingTweets: map[int64]bool{}}
	fl := &fakeLists{private: map[int64]bool{}, missing: map[int64]bool{}}
	svc := service.New(pool, f, f).WithLists(fl)
	hs := Handlers(svc)
	ctx := context.Background()
	var nextID int64 = 1000
	id := func() int64 { nextID++; return nextID }
	now := timestamppb.Now()
	handle := func(m proto.Message) {
		t.Helper()
		b, _ := proto.Marshal(m)
		e := consumer.Event{Type: string(proto.MessageName(m)), Payload: b}
		h, ok := hs[e.Type]
		if !ok {
			t.Fatalf("no handler for %s", e.Type)
		}
		if err := h(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	list := func(user int64) []item {
		t.Helper()
		p, err := svc.List(ctx, user, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []item
		for _, n := range p.Notifications {
			out = append(out, item{
				n.GetType(), n.GetActor().GetUserId(), n.GetTweet().GetId(), n.GetList().GetId(),
				n.GetModeration().GetAction(), n.GetModeration().GetTweetText(), n.GetModeration().GetAboutTweet(),
				n.GetModeration().GetAboutDirectMessage(),
			})
		}
		return out
	}
	expect := func(user int64, want ...item) {
		t.Helper()
		got := list(user)
		if len(got) != len(want) {
			t.Fatalf("user %d: got %+v, want %+v", user, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("user %d: got %+v, want %+v", user, got, want)
			}
		}
	}

	t.Run("follow requests", func(t *testing.T) {
		// 2 請求追蹤 10 → 取消 → 再請求 → 核准
		handle(&eventsv1.FollowRequested{EventId: id(), RequesterId: 2, TargetId: 10, CreateTime: now})
		expect(10, item{Type: followRequest, Actor: 2})
		handle(&eventsv1.FollowRequestRemoved{EventId: id(), RequesterId: 2, TargetId: 10, CreateTime: now})
		expect(10)
		handle(&eventsv1.FollowRequested{EventId: id(), RequesterId: 2, TargetId: 10, CreateTime: now})
		handle(&eventsv1.UserFollowed{EventId: id(), FollowerId: 2, FolloweeId: 10, FromRequest: true, CreateTime: now})
		expect(10) // 請求通知移除，也不通知「追蹤了你」
		expect(2, item{Type: requestAccepted, Actor: 10})
	})

	t.Run("lists", func(t *testing.T) {
		// 11 把 3 加入私人列表 50（不通知）、公開列表 51、52、53
		handle(&eventsv1.ListMemberAdded{EventId: id(), ListId: 50, OwnerId: 11, UserId: 3, Private: true, CreateTime: now})
		for _, l := range []int64{51, 52, 53} {
			handle(&eventsv1.ListMemberAdded{EventId: id(), ListId: l, OwnerId: 11, UserId: 3, CreateTime: now})
		}
		expect(3, item{Type: listAdded, Actor: 11, List: 53}, item{Type: listAdded, Actor: 11, List: 52}, item{Type: listAdded, Actor: 11, List: 51})
		// 53 已改為私人但事件還沒到：不顯示
		fl.private[53] = true
		expect(3, item{Type: listAdded, Actor: 11, List: 52}, item{Type: listAdded, Actor: 11, List: 51})
		handle(&eventsv1.ListMemberRemoved{EventId: id(), ListId: 51, OwnerId: 11, UserId: 3, CreateTime: now})
		handle(&eventsv1.ListPrivacyChanged{EventId: id(), ListId: 52, OwnerId: 11, Private: false, CreateTime: now}) // 改為公開：不影響
		expect(3, item{Type: listAdded, Actor: 11, List: 52})
		handle(&eventsv1.ListDeleted{EventId: id(), ListId: 52, OwnerId: 11, CreateTime: now})
		handle(&eventsv1.ListPrivacyChanged{EventId: id(), ListId: 53, OwnerId: 11, Private: true, CreateTime: now})
		expect(3)
		if n, _ := svc.UnreadCount(ctx, 3); n != 0 {
			t.Errorf("unread after lists removed = %d", n)
		}
	})

	t.Run("poll ended", func(t *testing.T) {
		// 12 的投票 700 結束；投票者分兩批送達，作者只收到一則
		handle(&eventsv1.PollEnded{EventId: id(), TweetId: 700, AuthorId: 12, EndTime: now, VoterIds: []int64{4, 5}})
		handle(&eventsv1.PollEnded{EventId: id(), TweetId: 700, AuthorId: 12, EndTime: now, VoterIds: []int64{6}})
		expect(12, item{Type: pollEnded, Actor: 12, Tweet: 700})
		for _, u := range []int64{4, 5, 6} {
			expect(u, item{Type: pollEnded, Actor: 12, Tweet: 700})
		}
		// 投票貼文刪除：通知一併移除
		handle(&eventsv1.TweetDeleted{EventId: id(), TweetId: 700, AuthorId: 12})
		expect(12)
		expect(4)
	})

	t.Run("edit removes mention", func(t *testing.T) {
		mention := notificationv1.NotificationType_NOTIFICATION_TYPE_MENTION
		handle(&eventsv1.TweetCreated{EventId: id(), TweetId: 900, AuthorId: 15, MentionedUserIds: []int64{16, 17}, CreateTime: now})
		expect(16, item{Type: mention, Actor: 15, Tweet: 900})
		handle(&eventsv1.TweetEdited{EventId: id(), TweetId: 900, AuthorId: 15, RemovedMentionedUserIds: []int64{16}, EditTime: now})
		expect(16)
		expect(17, item{Type: mention, Actor: 15, Tweet: 900})
		// 之後的編輯再提及：重新通知
		handle(&eventsv1.TweetEdited{EventId: id(), TweetId: 900, AuthorId: 15, NewlyMentionedUserIds: []int64{16}, EditTime: now})
		expect(16, item{Type: mention, Actor: 15, Tweet: 900})
	})

	t.Run("reports", func(t *testing.T) {
		// 案件 9：13 的貼文 800 被移除；檢舉者 7、8（分兩批），被檢舉者只收到一則
		resolved := func(reporters []int64) *eventsv1.ReportCaseResolved {
			return &eventsv1.ReportCaseResolved{
				EventId: id(), CaseId: 9, TweetId: 800, UserId: 13, TweetText: "bad", Action: removeTweet,
				ReporterIds: reporters, NotifySubject: true, ResolveTime: now,
			}
		}
		handle(resolved([]int64{7}))
		handle(resolved([]int64{8}))
		handle(&eventsv1.TweetDeleted{EventId: id(), TweetId: 800, AuthorId: 13}) // 移除貼文不會連帶刪除這些通知
		expect(13, item{Type: modAction, Action: removeTweet, Text: "bad", OnTweet: true})
		expect(7, item{Type: reportResolved, Action: removeTweet, Text: "bad", OnTweet: true})
		expect(8, item{Type: reportResolved, Action: removeTweet, Text: "bad", OnTweet: true})
		// 案件 10：帳號案件不處置，只告知檢舉者
		handle(&eventsv1.ReportCaseResolved{EventId: id(), CaseId: 10, UserId: 14, Action: dismiss, ReporterIds: []int64{7}, ResolveTime: now})
		expect(14)
		expect(7, item{Type: reportResolved, Action: dismiss}, item{Type: reportResolved, Action: removeTweet, Text: "bad", OnTweet: true})
		if n, _ := svc.UnreadCount(ctx, 7); n != 2 {
			t.Errorf("reporter unread = %d, want 2", n)
		}
		// 案件 11：私訊案件，傳送者 31 被停權，檢舉者 32
		handle(&eventsv1.ReportCaseResolved{
			EventId: id(), CaseId: 11, DirectMessageId: 600, UserId: 31, Action: suspend, ReporterIds: []int64{32}, NotifySubject: true, ResolveTime: now,
		})
		expect(32, item{Type: reportResolved, Action: suspend, OnDM: true})
		expect(31, item{Type: modAction, Action: suspend, OnDM: true})
	})
}
