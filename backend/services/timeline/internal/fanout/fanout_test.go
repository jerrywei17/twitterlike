package fanout

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

// fakeGraph：followers[author] 為追蹤者；分頁每頁 2 筆以測試翻頁。
type fakeGraph struct {
	followers map[int64][]int64
	failList  bool
}

func (g *fakeGraph) GetFollowCounts(_ context.Context, r *graphv1.GetFollowCountsRequest) (*graphv1.GetFollowCountsResponse, error) {
	fs, ok := g.followers[r.GetUserId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("not found"))
	}
	return &graphv1.GetFollowCountsResponse{FollowersCount: int64(len(fs))}, nil
}

func (g *fakeGraph) ListFollowerIds(_ context.Context, r *graphv1.ListFollowerIdsRequest) (*graphv1.ListFollowerIdsResponse, error) {
	if g.failList {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	fs := g.followers[r.GetUserId()]
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	end := min(start+2, len(fs))
	resp := &graphv1.ListFollowerIdsResponse{UserIds: fs[start:end]}
	if end < len(fs) {
		resp.NextPageToken = strconv.Itoa(end)
	}
	return resp, nil
}

func (g *fakeGraph) ListFollowingIds(context.Context, *graphv1.ListFollowingIdsRequest) (*graphv1.ListFollowingIdsResponse, error) {
	return &graphv1.ListFollowingIdsResponse{}, nil
}

// fakeTweets 模擬 tweet 服務：作者 1 在 Redis 之外還有一則較舊的貼文 50（用來驗證回填前會重建）。
type fakeTweets struct{}

func (fakeTweets) BatchListRecentTweetIds(_ context.Context, r *tweetv1.BatchListRecentTweetIdsRequest) (*tweetv1.BatchListRecentTweetIdsResponse, error) {
	resp := &tweetv1.BatchListRecentTweetIdsResponse{}
	for _, u := range r.GetUserIds() {
		if u == 1 {
			resp.Users = append(resp.Users, &tweetv1.UserTweetIds{UserId: 1, TweetIds: []int64{50}})
		}
	}
	return resp, nil
}

func ev(t *testing.T, m proto.Message) consumer.Event {
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return consumer.Event{Type: string(proto.MessageName(m)), Payload: b}
}

func TestFanout(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	g := &fakeGraph{followers: map[int64][]int64{
		1: {10, 11, 12, 13, 14}, // 一般帳號（跨 3 頁）
		2: {10, 11, 12, 13, 14, 15},
	}}
	hs := Handlers(New(st, g, rebuild.New(st, fakeTweets{}, g), Config{CelebrityThreshold: 6, BackfillCount: 3}))
	handle := func(m proto.Message) {
		t.Helper()
		e := ev(t, m)
		if err := hs[e.Type](ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	home := func(u int64) []int64 {
		t.Helper()
		ids, err := st.Page(ctx, []string{store.HomeKey(u)}, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	handle(&eventsv1.TweetCreated{TweetId: 100, AuthorId: 1})
	for _, u := range []int64{1, 10, 14} {
		if got := home(u); !slices.Equal(got, []int64{100}) {
			t.Errorf("home(%d) = %v, want [100]", u, got)
		}
	}

	// 大帳號：只寫自己的首頁與近期貼文，不推送
	handle(&eventsv1.TweetCreated{TweetId: 200, AuthorId: 2})
	if got := home(10); !slices.Equal(got, []int64{100}) {
		t.Errorf("celebrity tweet pushed: home(10) = %v", got)
	}
	if got := home(2); !slices.Equal(got, []int64{200}) {
		t.Errorf("home(2) = %v", got)
	}

	// graph 不認識作者：視為沒有追蹤者
	handle(&eventsv1.TweetCreated{TweetId: 300, AuthorId: 3})

	// graph 暫時故障：回傳錯誤讓 consumer 重試
	g.failList = true
	e := ev(t, &eventsv1.TweetCreated{TweetId: 101, AuthorId: 1})
	if err := hs[e.Type](ctx, e); err == nil {
		t.Error("expected retryable error")
	}
	g.failList = false
	handle(&eventsv1.TweetCreated{TweetId: 101, AuthorId: 1})

	// 追蹤：先重建作者近期貼文（補回 50），再回填最近 3 則；取消追蹤全部移除
	handle(&eventsv1.UserFollowed{FollowerId: 20, FolloweeId: 1})
	if got := home(20); !slices.Equal(got, []int64{101, 100, 50}) {
		t.Errorf("backfill: home(20) = %v", got)
	}
	handle(&eventsv1.UserUnfollowed{FollowerId: 20, FolloweeId: 1})
	if got := home(20); len(got) != 0 {
		t.Errorf("after unfollow: home(20) = %v", got)
	}

	// 回覆不推送
	handle(&eventsv1.TweetCreated{TweetId: 102, AuthorId: 1, InReplyToTweetId: 200, ConversationId: 200})
	if got := home(10); !slices.Equal(got, []int64{101, 100}) {
		t.Errorf("reply pushed: home(10) = %v", got)
	}
	if got := home(1); !slices.Equal(got, []int64{101, 100}) {
		t.Errorf("reply in author's home: %v", got)
	}

	// 刪除：從作者的近期貼文與首頁移除，之後追蹤也不會回填
	handle(&eventsv1.TweetDeleted{TweetId: 101, AuthorId: 1})
	if got := home(1); !slices.Equal(got, []int64{100}) {
		t.Errorf("after delete: home(1) = %v", got)
	}
	handle(&eventsv1.UserFollowed{FollowerId: 21, FolloweeId: 1})
	if got := home(21); !slices.Equal(got, []int64{100, 50}) {
		t.Errorf("backfill after delete: home(21) = %v", got)
	}

	handle(&eventsv1.UserDeleted{UserId: 10})
	if got := home(10); len(got) != 0 {
		t.Errorf("deleted user home = %v", got)
	}

	bad := consumer.Event{Type: string(proto.MessageName(&eventsv1.TweetCreated{})), Payload: []byte{0xff}}
	if err := hs[bad.Type](ctx, bad); err == nil {
		t.Error("expected permanent decode error")
	}
}
