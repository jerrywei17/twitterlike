// Package rebuild 從資料來源（graph、tweet）重建 Redis 中不完整的 timeline 資料。
//
// 一般情況下資料由 fanout 即時維護；只有沒有完整標記的 set（Redis 遺失資料、或新使用者第一次讀取）
// 才需要重建。重建結果與既有內容取聯集，因此不會蓋掉重建期間的新推送。
package rebuild

import (
	"context"
	"fmt"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

const (
	batchUsers        = 100 // tweet BatchListRecentTweetIds 上限
	followingPage     = 200 // graph ListFollowing 上限
	homePerAuthor     = 20  // 重建首頁時每位追蹤對象取幾則
	userListPerAuthor = store.DefaultUserCap
)

type Tweets interface {
	BatchListRecentTweetIds(context.Context, *tweetv1.BatchListRecentTweetIdsRequest) (*tweetv1.BatchListRecentTweetIdsResponse, error)
}

type Graph interface {
	ListFollowingIds(context.Context, *graphv1.ListFollowingIdsRequest) (*graphv1.ListFollowingIdsResponse, error)
}

type Rebuilder struct {
	store  *store.Store
	tweets Tweets
	graph  Graph
}

func New(st *store.Store, tweets Tweets, graph Graph) *Rebuilder {
	return &Rebuilder{store: st, tweets: tweets, graph: graph}
}

// EnsureUserLists 重建沒有完整標記的作者近期貼文。
func (r *Rebuilder) EnsureUserLists(ctx context.Context, authorIDs ...int64) error {
	if len(authorIDs) == 0 {
		return nil
	}
	keys := make([]string, len(authorIDs))
	for i, a := range authorIDs {
		keys[i] = store.UserKey(a)
	}
	done, err := r.store.Complete(ctx, keys...)
	if err != nil {
		return err
	}
	var missing []int64
	for i, ok := range done {
		if !ok {
			missing = append(missing, authorIDs[i])
		}
	}
	return r.UserLists(ctx, missing)
}

// UserLists 從 tweet 服務重建作者近期貼文。
func (r *Rebuilder) UserLists(ctx context.Context, authorIDs []int64) error {
	for chunk := range chunks(authorIDs, batchUsers) {
		recent, err := r.recent(ctx, chunk, userListPerAuthor)
		if err != nil {
			return err
		}
		for _, a := range chunk {
			if err := r.store.FillUser(ctx, a, recent[a]); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnsureHome 首頁沒有完整標記時重建。
func (r *Rebuilder) EnsureHome(ctx context.Context, userID int64) error {
	done, err := r.store.Complete(ctx, store.HomeKey(userID))
	if err != nil || done[0] {
		return err
	}
	return r.Home(ctx, userID)
}

// Home 以「追蹤對象與自己各自最近的貼文」重建首頁。任何一步失敗都不會留下完整標記，下次讀取會再試。
func (r *Rebuilder) Home(ctx context.Context, userID int64) error {
	authors := []int64{userID}
	for token := ""; ; {
		page, err := r.graph.ListFollowingIds(ctx, &graphv1.ListFollowingIdsRequest{UserId: userID, PageSize: followingPage, PageToken: token})
		if err != nil {
			return fmt.Errorf("list following: %w", err)
		}
		authors = append(authors, page.GetUserIds()...)
		if token = page.GetNextPageToken(); token == "" {
			break
		}
	}
	var ids []int64
	for chunk := range chunks(authors, batchUsers) {
		recent, err := r.recent(ctx, chunk, homePerAuthor)
		if err != nil {
			return err
		}
		for _, v := range recent {
			ids = append(ids, v...)
		}
	}
	return r.store.FillHome(ctx, userID, ids) // 超過上限的由 store 裁掉最舊的
}

func (r *Rebuilder) recent(ctx context.Context, authors []int64, per int32) (map[int64][]int64, error) {
	resp, err := r.tweets.BatchListRecentTweetIds(ctx, &tweetv1.BatchListRecentTweetIdsRequest{UserIds: authors, LimitPerUser: per})
	if err != nil {
		return nil, fmt.Errorf("recent tweets: %w", err)
	}
	out := make(map[int64][]int64, len(resp.GetUsers()))
	for _, u := range resp.GetUsers() {
		out[u.GetUserId()] = u.GetTweetIds()
	}
	return out, nil
}

func chunks(ids []int64, n int) func(func([]int64) bool) {
	return func(yield func([]int64) bool) {
		for i := 0; i < len(ids); i += n {
			if !yield(ids[i:min(i+n, len(ids))]) {
				return
			}
		}
	}
}
