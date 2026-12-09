package service

import (
	"context"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	timelinev1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

// newerField 模擬 tweet／user 服務先部署了 timeline 還不認得的新欄位（解碼後成為 unknown field）。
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

// timeline 原封不動轉傳 tweet 與 user 服務的訊息：上游新增的欄位不必等 timeline 重新部署，
// 就會以 protobuf binary 傳到客戶端（web 以 binary 呼叫；JSON 會丟掉 unknown field）。
// 若改成複製欄位組出新的 Tweet／Profile，這個測試會失敗。
func TestForwardsFieldsUnknownToTimeline(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	orig := newerField(t, &tweetv1.Tweet{Id: 10, AuthorId: 5, Text: "orig", QuotedTweet: &tweetv1.Tweet{Id: 9, AuthorId: 5}})
	f := &fakes{
		following: map[int64][]int64{1: {2, 5}},
		tweets: map[int64]*tweetv1.Tweet{
			10: orig,
			11: newerField(t, &tweetv1.Tweet{Id: 11, AuthorId: 2, RetweetOfTweetId: 10, RetweetOfUserId: 5, RetweetedTweet: orig}),
		},
		profiles: map[int64]*userv1.Profile{
			2: newerField(t, &userv1.Profile{UserId: 2, Handle: "two"}),
			5: newerField(t, &userv1.Profile{UserId: 5, Handle: "five"}),
		},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	_ = st.FillHome(ctx, 1, []int64{11})
	p, err := svc.Home(ctx, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	// 經過與 RPC 回應相同的 binary 編碼
	b, err := proto.Marshal(&timelinev1.GetHomeTimelineResponse{Items: p.Items})
	if err != nil {
		t.Fatal(err)
	}
	var got timelinev1.GetHomeTimelineResponse
	if err := proto.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %v", got.Items)
	}
	it := got.Items[0]
	for name, m := range map[string]proto.Message{
		"tweet":                  it.GetTweet(),
		"retweeted tweet":        it.GetTweet().GetRetweetedTweet(),
		"author":                 it.GetAuthor(),
		"retweeted tweet author": it.GetRetweetedTweetAuthor(),
	} {
		if len(m.ProtoReflect().GetUnknown()) == 0 {
			t.Errorf("%s lost the field timeline does not know", name)
		}
	}
}
