package rebuild

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type fake struct {
	following map[int64][]int64
	tweets    map[int64][]int64 // 作者 → 貼文（最新在前）
	down      bool
	calls     int
}

func (f *fake) ListFollowingIds(_ context.Context, r *graphv1.ListFollowingIdsRequest) (*graphv1.ListFollowingIdsResponse, error) {
	if f.down {
		return nil, errors.New("graph down")
	}
	fs := f.following[r.GetUserId()]
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	end := min(start+int(r.GetPageSize()), len(fs))
	resp := &graphv1.ListFollowingIdsResponse{UserIds: fs[start:end]}
	if end < len(fs) {
		resp.NextPageToken = strconv.Itoa(end)
	}
	return resp, nil
}

func (f *fake) BatchListRecentTweetIds(_ context.Context, r *tweetv1.BatchListRecentTweetIdsRequest) (*tweetv1.BatchListRecentTweetIdsResponse, error) {
	f.calls++
	if len(r.GetUserIds()) > batchUsers {
		return nil, errors.New("too many users")
	}
	resp := &tweetv1.BatchListRecentTweetIdsResponse{}
	for _, u := range r.GetUserIds() {
		if ts := f.tweets[u]; len(ts) > 0 {
			resp.Users = append(resp.Users, &tweetv1.UserTweetIds{UserId: u, TweetIds: ts[:min(len(ts), int(r.GetLimitPerUser()))]})
		}
	}
	return resp, nil
}

func TestRebuild(t *testing.T) {
	ctx := context.Background()
	rdb := redistest.New(t)
	st := store.New(rdb)
	// 使用者 1 追蹤 250 人（跨 graph 分頁、tweet 分批）
	following := make([]int64, 250)
	tweets := map[int64][]int64{1: {5000}}
	for i := range following {
		following[i] = int64(100 + i)
		tweets[following[i]] = []int64{int64(10000 + i)}
	}
	tweets[100] = []int64{3, 2, 1}
	f := &fake{following: map[int64][]int64{1: following}, tweets: tweets}
	r := New(st, f, f)
	page := func(key string) []int64 {
		ids, err := st.Page(ctx, []string{key}, 0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	// Redis 遺失後只收到一則新推送：首頁沒有完整標記 → 重建並保留新推送
	_ = st.PushToHomes(ctx, []int64{1}, 99999)
	if err := r.EnsureHome(ctx, 1); err != nil {
		t.Fatal(err)
	}
	got := page(store.HomeKey(1))
	if len(got) != 1+1+250+2 || got[0] != 99999 || !slices.Contains(got, 5000) || !slices.Contains(got, 10249) {
		t.Errorf("rebuilt home has %d items: %v...", len(got), got[:min(5, len(got))])
	}
	calls := f.calls
	if err := r.EnsureHome(ctx, 1); err != nil || f.calls != calls {
		t.Errorf("complete home rebuilt again (calls %d → %d, err %v)", calls, f.calls, err)
	}

	// 依賴故障：不留完整標記，下次再試
	f.down = true
	if err := r.EnsureHome(ctx, 2); err == nil {
		t.Error("expected error")
	}
	if c, _ := st.Complete(ctx, store.HomeKey(2)); c[0] {
		t.Error("failed rebuild marked home complete")
	}
	f.down = false

	// 作者近期貼文：只重建沒有標記的；保留重建前就有的新貼文
	_ = st.AddTweet(ctx, 100, 4)
	if err := r.EnsureUserLists(ctx, 100, 101, 999); err != nil {
		t.Fatal(err)
	}
	if got := page(store.UserKey(100)); !slices.Equal(got, []int64{4, 3, 2, 1}) {
		t.Errorf("user list 100 = %v", got)
	}
	if c, _ := st.Complete(ctx, store.UserKey(999)); !c[0] {
		t.Error("author without tweets not marked complete (would be refetched every time)")
	}
	calls = f.calls
	_ = r.EnsureUserLists(ctx, 100, 101, 999)
	if f.calls != calls {
		t.Error("complete user lists refetched")
	}
}
