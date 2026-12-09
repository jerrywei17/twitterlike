package service

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/notification/migrations"
)

// newerField 模擬 tweet／user 服務先部署了 notification 還不認得的新欄位（解碼後成為 unknown field）。
func newerField[T proto.Message](t *testing.T, m T) T {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	b = protowire.AppendTag(b, 9999, protowire.VarintType)
	b = protowire.AppendVarint(b, 1)
	out := m.ProtoReflect().New().Interface().(T)
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	return out
}

type newerUpstream struct{ t *testing.T }

func (u newerUpstream) BatchGetTweets(_ context.Context, r *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	var out []*tweetv1.Tweet
	for _, id := range r.GetIds() {
		out = append(out, newerField(u.t, &tweetv1.Tweet{Id: id, AuthorId: 1}))
	}
	return &tweetv1.BatchGetTweetsResponse{Tweets: out}, nil
}

func (u newerUpstream) BatchGetProfiles(_ context.Context, r *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error) {
	var out []*userv1.Profile
	for _, id := range r.GetUserIds() {
		out = append(out, newerField(u.t, &userv1.Profile{UserId: id}))
	}
	return &userv1.BatchGetProfilesResponse{Profiles: out}, nil
}

// notification 原封不動轉傳 tweet 與 user 服務的訊息（理由見 timeline 的 TestForwardsFieldsUnknownToTimeline）。
func TestForwardsFieldsUnknownToNotification(t *testing.T) {
	ctx := context.Background()
	up := newerUpstream{t}
	svc := New(pgtest.New(t, migrations.FS), up, up)
	if err := svc.Notify(ctx, Event{ID: 1, Recipient: 1, Type: notificationv1.NotificationType_NOTIFICATION_TYPE_LIKE, Actor: 2, TweetID: 10, Time: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p, err := svc.List(ctx, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := proto.Marshal(&notificationv1.ListNotificationsResponse{Notifications: p.Notifications})
	if err != nil {
		t.Fatal(err)
	}
	var got notificationv1.ListNotificationsResponse
	if err := proto.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Notifications) != 1 {
		t.Fatalf("notifications = %v", got.Notifications)
	}
	n := got.Notifications[0]
	if len(n.GetActor().ProtoReflect().GetUnknown()) == 0 {
		t.Error("actor lost the field notification does not know")
	}
	if len(n.GetTweet().ProtoReflect().GetUnknown()) == 0 {
		t.Error("tweet lost the field notification does not know")
	}
}
