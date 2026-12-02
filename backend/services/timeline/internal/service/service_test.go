package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"connectrpc.com/connect"

	graphv1 "github.com/twitterlike/backend/gen/twitterlike/graph/v1"
	tweetv1 "github.com/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/twitterlike/backend/libs/testutil/redistest"
	"github.com/twitterlike/backend/services/timeline/internal/store"
)

type fakes struct {
	popular   map[int64][]int64
	graphDown bool
	tweets    map[int64]*tweetv1.Tweet
	profiles  map[int64]*userv1.Profile
}

func (f *fakes) ListPopularFollowing(_ context.Context, r *graphv1.ListPopularFollowingRequest) (*graphv1.ListPopularFollowingResponse, error) {
	if f.graphDown {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	return &graphv1.ListPopularFollowingResponse{UserIds: f.popular[r.GetUserId()]}, nil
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
		popular:  map[int64][]int64{1: {9}}, // 使用者 1 追蹤大帳號 9
		tweets:   map[int64]*tweetv1.Tweet{},
		profiles: map[int64]*userv1.Profile{2: {UserId: 2, Handle: "two"}, 9: {UserId: 9, Handle: "nine"}},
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

	svc := New(st, f, f, f, 10)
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

	// graph 故障：降級為只回傳已推送的
	f.graphDown = true
	p, err := svc.Home(ctx, 1, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(p); !slices.Equal(got, []int64{105, 103, 101}) {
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
