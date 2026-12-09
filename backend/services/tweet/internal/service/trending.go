package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	// TrendingWindow 是熱門標籤統計的期間。
	TrendingWindow = 24 * time.Hour
	// TrendingTTL 是熱門標籤快取的有效時間。
	TrendingTTL          = time.Minute
	DefaultTrendingLimit = 10
	MaxTrendingLimit     = 30
)

// Trend 是一個熱門標籤。
type Trend struct {
	Tag        string // 不含 #，取最近一則貼文中的寫法
	TweetCount int64
	UserCount  int64
}

// trendCache 是每個服務實例各自的快取；更新時持有鎖，同時到期的請求只查詢一次。
type trendCache struct {
	mu    sync.Mutex
	at    time.Time
	items []Trend
}

// Trending 回傳最近 TrendingWindow 內最熱門的標籤（依使用人數、貼文數排序）。
func (s *Service) Trending(ctx context.Context, limit int32) ([]Trend, error) {
	switch {
	case limit == 0:
		limit = DefaultTrendingLimit
	case limit < 0 || limit > MaxTrendingLimit:
		return nil, fmt.Errorf("%w: limit must be 1-%d", ErrInvalidArgument, MaxTrendingLimit)
	}
	c := s.trend
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := s.now(); c.items == nil || now.Sub(c.at) >= TrendingTTL {
		items, err := s.loadTrending(ctx, now)
		if err != nil {
			return nil, err
		}
		c.items, c.at = items, now
	}
	return c.items[:min(int(limit), len(c.items))], nil
}

func (s *Service) loadTrending(ctx context.Context, now time.Time) ([]Trend, error) {
	q := store.New(s.pool)
	rows, err := q.TrendingHashtags(ctx, store.TrendingHashtagsParams{
		MinID: idgen.MinID(now.Add(-TrendingWindow)), MaxRows: MaxTrendingLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("trending hashtags: %w", err)
	}
	// 顯示寫法：取每個標籤最近一則貼文中的原文（例如 #GoLang 而不是 golang）
	latest := make([]int64, len(rows))
	for i, r := range rows {
		latest[i] = r.LatestID
	}
	tweets, err := q.GetTweetsByIDs(ctx, latest)
	if err != nil {
		return nil, fmt.Errorf("trending samples: %w", err)
	}
	text := make(map[int64]string, len(tweets))
	for _, t := range tweets {
		text[t.ID] = t.Text
	}
	items := make([]Trend, len(rows))
	for i, r := range rows {
		items[i] = Trend{Tag: r.Tag, TweetCount: r.TweetCount, UserCount: r.UserCount}
		for _, h := range FindHashtags(text[r.LatestID]) {
			if strings.ToLower(h.Tag) == r.Tag {
				items[i].Tag = h.Tag
				break
			}
		}
	}
	return items, nil
}
