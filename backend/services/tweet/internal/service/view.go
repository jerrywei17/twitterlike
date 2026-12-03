package service

import (
	"context"
	"fmt"

	"github.com/twitterlike/backend/services/tweet/internal/store"
)

// View 是呈現給某位讀者的貼文：含讀者是否已按讚／轉推，轉推時附上原文。
type View struct {
	store.Tweet
	Liked     bool
	Retweeted bool
	// 轉推時為原文（只有一層）。
	Original *View
	// 附加的圖片，依順序。
	Media []store.TweetMedia
}

// hydrate 依 rows 順序組出 View。原文已刪除的轉推、與讀者之間有封鎖關係的作者（含被轉推的原文作者）會被略過；
// viewer 為 0 表示未登入。
func (s *Service) hydrate(ctx context.Context, q *store.Queries, viewer int64, rows []store.Tweet) ([]View, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	var origIDs []int64
	for _, r := range rows {
		if r.RetweetOfTweetID != 0 {
			origIDs = append(origIDs, r.RetweetOfTweetID)
		}
	}
	origs := map[int64]store.Tweet{}
	if len(origIDs) > 0 {
		os, err := q.GetTweetsByIDs(ctx, origIDs)
		if err != nil {
			return nil, fmt.Errorf("get originals: %w", err)
		}
		for _, o := range os {
			origs[o.ID] = o
		}
	}

	liked, retweeted := map[int64]bool{}, map[int64]bool{}
	if viewer != 0 {
		var ids []int64
		for _, r := range rows {
			if r.RetweetOfTweetID == 0 {
				ids = append(ids, r.ID)
			}
		}
		for id := range origs {
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			ls, err := q.LikedAmong(ctx, store.LikedAmongParams{UserID: viewer, TweetIds: ids})
			if err != nil {
				return nil, fmt.Errorf("liked among: %w", err)
			}
			rs, err := q.RetweetedAmong(ctx, store.RetweetedAmongParams{UserID: viewer, TweetIds: ids})
			if err != nil {
				return nil, fmt.Errorf("retweeted among: %w", err)
			}
			for _, id := range ls {
				liked[id] = true
			}
			for _, id := range rs {
				retweeted[id] = true
			}
		}
	}

	// 與讀者之間有封鎖關係（任一方向）的作者，其貼文與被轉推的原文都不呈現。
	hidden := map[int64]bool{}
	if viewer != 0 {
		var authors []int64
		for _, r := range rows {
			authors = append(authors, r.AuthorID)
		}
		for _, o := range origs {
			authors = append(authors, o.AuthorID)
		}
		ids, err := q.BlockRelatedAmong(ctx, store.BlockRelatedAmongParams{UserID: viewer, UserIds: authors})
		if err != nil {
			return nil, fmt.Errorf("blocks: %w", err)
		}
		for _, id := range ids {
			hidden[id] = true
		}
	}

	// 圖片：一般貼文與被轉推的原文（轉推列本身沒有圖片）。
	withMedia := make([]int64, 0, len(rows)+len(origs))
	for _, r := range rows {
		if r.RetweetOfTweetID == 0 {
			withMedia = append(withMedia, r.ID)
		}
	}
	for id := range origs {
		withMedia = append(withMedia, id)
	}
	media, err := mediaOf(ctx, q, withMedia)
	if err != nil {
		return nil, err
	}

	out := make([]View, 0, len(rows))
	for _, r := range rows {
		if hidden[r.AuthorID] {
			continue
		}
		if r.RetweetOfTweetID == 0 {
			out = append(out, View{Tweet: r, Liked: liked[r.ID], Retweeted: retweeted[r.ID], Media: media[r.ID]})
			continue
		}
		o, ok := origs[r.RetweetOfTweetID]
		if !ok || hidden[o.AuthorID] {
			continue
		}
		out = append(out, View{Tweet: r, Original: &View{Tweet: o, Liked: liked[o.ID], Retweeted: retweeted[o.ID], Media: media[o.ID]}})
	}
	return out, nil
}
