package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"connectrpc.com/connect"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type fakes struct {
	following map[int64][]int64
	popular   map[int64][]int64
	graphDown bool
	tweets    map[int64]*tweetv1.Tweet
	hidden    map[int64]bool // 不出現在 BatchListRecentTweetIds（模擬只在 Redis 中的舊資料）
	profiles  map[int64]*userv1.Profile
	muted     map[int64][]int64 // 讀者 → 應隱藏的作者
}

func (f *fakes) FilterHiddenUsers(_ context.Context, r *graphv1.FilterHiddenUsersRequest) (*graphv1.FilterHiddenUsersResponse, error) {
	if f.graphDown {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	var out []int64
	for _, id := range r.GetUserIds() {
		if slices.Contains(f.muted[r.GetUserId()], id) {
			out = append(out, id)
		}
	}
	return &graphv1.FilterHiddenUsersResponse{HiddenUserIds: out}, nil
}

func (f *fakes) ListPopularFollowing(_ context.Context, r *graphv1.ListPopularFollowingRequest) (*graphv1.ListPopularFollowingResponse, error) {
	if f.graphDown {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	return &graphv1.ListPopularFollowingResponse{UserIds: f.popular[r.GetUserId()]}, nil
}

func (f *fakes) ListFollowingIds(_ context.Context, r *graphv1.ListFollowingIdsRequest) (*graphv1.ListFollowingIdsResponse, error) {
	if f.graphDown {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	return &graphv1.ListFollowingIdsResponse{UserIds: f.following[r.GetUserId()]}, nil
}

// BatchListRecentTweetIds 由 f.tweets 依作者彙整（最新在前）。
func (f *fakes) BatchListRecentTweetIds(_ context.Context, r *tweetv1.BatchListRecentTweetIdsRequest) (*tweetv1.BatchListRecentTweetIdsResponse, error) {
	resp := &tweetv1.BatchListRecentTweetIdsResponse{}
	for _, u := range r.GetUserIds() {
		var ids []int64
		for id, t := range f.tweets {
			if t.GetAuthorId() == u && !f.hidden[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			slices.Sort(ids)
			slices.Reverse(ids)
			resp.Users = append(resp.Users, &tweetv1.UserTweetIds{UserId: u, TweetIds: ids})
		}
	}
	return resp, nil
}

func (f *fakes) BatchGetTweets(_ context.Context, r *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	var out []*tweetv1.Tweet
	for _, id := range r.GetIds() {
		if t, ok := f.tweets[id]; ok {
			out = append(out, t)
		}
	}
	return &tweetv1.BatchGetTweetsResponse{Tweets: out}, nil
}

func (f *fakes) BatchGetProfiles(_ context.Context, r *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error) {
	var out []*userv1.Profile
	for _, id := range r.GetUserIds() {
		if p, ok := f.profiles[id]; ok {
			out = append(out, p)
		}
	}
	return &userv1.BatchGetProfilesResponse{Profiles: out}, nil
}

func TestHome(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	f := &fakes{
		following: map[int64][]int64{1: {2, 9}},
		popular:   map[int64][]int64{1: {9}}, // 使用者 1 追蹤大帳號 9
		tweets:    map[int64]*tweetv1.Tweet{},
		profiles:  map[int64]*userv1.Profile{2: {UserId: 2, Handle: "two"}, 9: {UserId: 9, Handle: "nine"}},
	}
	addTweet := func(id, author int64) {
		f.tweets[id] = &tweetv1.Tweet{Id: id, AuthorId: author}
	}
	// 一般作者 2 的貼文已推送給 1；大帳號 9 的貼文只在其近期貼文中
	for _, id := range []int64{101, 103, 105} {
		addTweet(id, 2)
		_ = st.PushToHomes(ctx, []int64{1}, id)
	}
	for _, id := range []int64{102, 104} {
		addTweet(id, 9)
		_ = st.AddTweet(ctx, 9, id)
	}
	_ = st.PushToHomes(ctx, []int64{1}, 106) // 已刪除的貼文
	_ = st.PushToHomes(ctx, []int64{1}, 107) // 作者已刪除
	addTweet(107, 3)

	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	ids := func(p Page) []int64 {
		var out []int64
		for _, it := range p.Items {
			out = append(out, it.GetTweet().GetId())
		}
		return out
	}

	p1, err := svc.Home(ctx, 1, 4, "")
	if err != nil {
		t.Fatal(err)
	}
	// 取得 107 106 105 104：前兩則被略過，但仍算在本頁
	if got := ids(p1); !slices.Equal(got, []int64{105, 104}) || p1.NextPageToken == "" {
		t.Fatalf("page 1 = %v token=%q", got, p1.NextPageToken)
	}
	if p1.Items[1].GetAuthor().GetHandle() != "nine" {
		t.Errorf("author not hydrated: %+v", p1.Items[1])
	}
	p2, err := svc.Home(ctx, 1, 4, p1.NextPageToken)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(p2); !slices.Equal(got, []int64{103, 102, 101}) || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %v token=%q", got, p2.NextPageToken)
	}

	// graph 故障：降級為只回傳首頁 set 的內容（第一次讀取時重建過，已含大帳號 9 的近期貼文）
	f.graphDown = true
	p, err := svc.Home(ctx, 1, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(p); !slices.Equal(got, []int64{105, 104, 103, 102, 101}) {
		t.Errorf("degraded = %v", got)
	}

	if p, err := svc.Home(ctx, 42, 0, ""); err != nil || len(p.Items) != 0 || p.NextPageToken != "" {
		t.Errorf("empty timeline = %+v, %v", p, err)
	}
	for _, c := range []struct {
		size  int32
		token string
	}{{MaxPageSize + 1, ""}, {-1, ""}, {10, "junk"}} {
		if _, err := svc.Home(ctx, 1, c.size, c.token); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("Home(size=%d, token=%q) err = %v", c.size, c.token, err)
		}
	}
}

// Redis 資料全部遺失後，第一次讀取就能從 graph + tweet 重建出相同的首頁。
func TestHomeAfterRedisLoss(t *testing.T) {
	ctx := context.Background()
	rdb := redistest.New(t)
	st := store.New(rdb)
	f := &fakes{
		following: map[int64][]int64{1: {2, 9}},
		popular:   map[int64][]int64{1: {9}},
		tweets: map[int64]*tweetv1.Tweet{
			10: {Id: 10, AuthorId: 1}, 11: {Id: 11, AuthorId: 2}, 12: {Id: 12, AuthorId: 9}, 13: {Id: 13, AuthorId: 3},
		},
		profiles: map[int64]*userv1.Profile{1: {UserId: 1}, 2: {UserId: 2}, 9: {UserId: 9}, 3: {UserId: 3}},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	ids := func() []int64 {
		t.Helper()
		p, err := svc.Home(ctx, 1, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, it := range p.Items {
			out = append(out, it.GetTweet().GetId())
		}
		return out
	}
	want := []int64{12, 11, 10} // 不含未追蹤的 3
	if got := ids(); !slices.Equal(got, want) {
		t.Fatalf("first read = %v, want %v", got, want)
	}
	if err := rdb.FlushAll(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, want) {
		t.Errorf("after FLUSHALL = %v, want %v", got, want)
	}
}

func TestHomeRetweets(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	orig := &tweetv1.Tweet{Id: 10, AuthorId: 5, Text: "orig"}
	f := &fakes{
		following: map[int64][]int64{1: {2, 5}},
		tweets: map[int64]*tweetv1.Tweet{
			10: orig,
			11: {Id: 11, AuthorId: 2, RetweetOfTweetId: 10, RetweetOfUserId: 5, RetweetedTweet: orig},
			12: {Id: 12, AuthorId: 2, RetweetOfTweetId: 99, RetweetOfUserId: 6, RetweetedTweet: &tweetv1.Tweet{Id: 99, AuthorId: 6}},
		},
		profiles: map[int64]*userv1.Profile{2: {UserId: 2, Handle: "two"}, 5: {UserId: 5, Handle: "five"}},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	_ = st.FillHome(ctx, 1, []int64{10, 11, 12})
	p, err := svc.Home(ctx, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// 12：原文作者已刪除 → 略過；11 是 10 的轉推 → 只顯示較新的 11
	if len(p.Items) != 1 || p.Items[0].GetTweet().GetId() != 11 ||
		p.Items[0].GetAuthor().GetHandle() != "two" || p.Items[0].GetRetweetedTweetAuthor().GetHandle() != "five" {
		t.Fatalf("items = %v", p.Items)
	}
}

func TestHomeHidesMutedAuthors(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	orig := &tweetv1.Tweet{Id: 10, AuthorId: 5, Text: "by muted"}
	f := &fakes{
		following: map[int64][]int64{1: {2, 5}},
		tweets: map[int64]*tweetv1.Tweet{
			10: orig,
			11: {Id: 11, AuthorId: 2, RetweetOfTweetId: 10, RetweetOfUserId: 5, RetweetedTweet: orig},
			12: {Id: 12, AuthorId: 2, Text: "by 2"},
		},
		profiles: map[int64]*userv1.Profile{2: {UserId: 2}, 5: {UserId: 5}},
		muted:    map[int64][]int64{1: {5}},
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10)
	_ = st.FillHome(ctx, 1, []int64{10, 11, 12})
	p, err := svc.Home(ctx, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.Items[0].GetTweet().GetId() != 12 {
		t.Fatalf("items = %v", p.Items)
	}
}
