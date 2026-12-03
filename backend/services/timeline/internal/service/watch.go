package service

import (
	"context"
	"log/slog"

	graphv1 "github.com/twitterlike/backend/gen/twitterlike/graph/v1"
	"github.com/twitterlike/backend/libs/live"
	"github.com/twitterlike/backend/services/timeline/internal/store"
)

// MaxNewItemCount 是 WatchHomeTimeline 回報的上限。
const MaxNewItemCount = 20

// WatchHome 先送出首頁比 sinceID 新的項目數，之後有新推送（或追蹤的大帳號發文）時重新計算，改變時再送。
// 追蹤的大帳號在串流開始時決定；之後新追蹤的大帳號在下次重新連線時才納入。
func (s *Service) WatchHome(ctx context.Context, sub *store.Subscriber, cfg live.WatchConfig, userID, sinceID int64, send func(int32) error) error {
	pop, err := s.graph.ListPopularFollowing(ctx, &graphv1.ListPopularFollowingRequest{UserId: userID, MinFollowersCount: s.celebrityThreshold})
	if err != nil {
		slog.WarnContext(ctx, "list popular following failed; watching pushed timeline only", "err", err)
	}
	popular := pop.GetUserIds()
	channels := []string{store.HomeChannel(userID)}
	for _, id := range popular {
		channels = append(channels, store.UserChannel(id))
	}
	sig, cancel := sub.Subscribe(channels...)
	defer cancel()
	return live.Watch(ctx, cfg, sig, func(ctx context.Context) (int32, error) {
		return s.newItemCount(ctx, userID, sinceID, popular)
	}, send)
}

// newItemCount 是首頁中比 sinceID 新、會出現在 GetHomeTimeline 的項目數（不含自己的貼文），最多 MaxNewItemCount。
func (s *Service) newItemCount(ctx context.Context, userID, sinceID int64, popular []int64) (int32, error) {
	keys := []string{store.HomeKey(userID)}
	for _, id := range popular {
		keys = append(keys, store.UserKey(id))
	}
	// 多取一些：hydrate 會略過已刪除、靜音的項目與自己的貼文
	ids, err := s.store.Page(ctx, keys, 0, 2*MaxNewItemCount)
	if err != nil {
		return 0, err
	}
	n := 0
	for n < len(ids) && ids[n] > sinceID {
		n++
	}
	if n == 0 {
		return 0, nil
	}
	items, err := s.hydrate(ctx, userID, ids[:n])
	if err != nil {
		return 0, err
	}
	var count int32
	for _, it := range items {
		if it.GetAuthor().GetUserId() != userID {
			count++
		}
	}
	return min(count, MaxNewItemCount), nil
}
