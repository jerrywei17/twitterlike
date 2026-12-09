package service

import (
	"context"
	"fmt"

	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

// View 是呈現給某位讀者的貼文：含讀者是否已按讚／轉推／加入書籤，轉推時附上原文。
type View struct {
	store.Tweet
	Liked      bool
	Retweeted  bool
	Bookmarked bool
	// 是否為作者目前釘選的貼文（與讀者無關）。
	Pinned bool
	// 轉推時為原文（只有一層）。
	Original *View
	// 引用時為被引用的貼文（只有一層，不含讀者的按讚／轉推狀態）；已刪除或有封鎖關係時為 nil。
	Quoted *View
	// 附加的圖片，依順序。
	Media []store.TweetMedia
	// 附加的投票（依讀者決定是否隱藏結果）；沒有時為 nil。
	Poll *Poll
}

// hydrate 依 rows 順序組出 View（含轉推的原文、引用的貼文）。原文已刪除的轉推、與讀者之間有封鎖關係的作者（含被轉推的原文作者）、
// 讀者看不到的受保護作者會被略過；被引用的貼文已刪除、作者有封鎖關係或受保護時，只是不附上 Quoted；
// @提及以 handle 目前的擁有者重新解析（linkMentions）；viewer 為 0 表示未登入。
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

	// 被引用的貼文：一般貼文與被轉推的原文都可能是引用
	var quotedIDs []int64
	for _, r := range rows {
		if r.QuotedTweetID != 0 {
			quotedIDs = append(quotedIDs, r.QuotedTweetID)
		}
	}
	for _, o := range origs {
		if o.QuotedTweetID != 0 {
			quotedIDs = append(quotedIDs, o.QuotedTweetID)
		}
	}
	quoted := map[int64]store.Tweet{}
	if len(quotedIDs) > 0 {
		qs, err := q.GetTweetsByIDs(ctx, quotedIDs)
		if err != nil {
			return nil, fmt.Errorf("get quoted: %w", err)
		}
		for _, t := range qs {
			quoted[t.ID] = t
		}
	}

	liked, retweeted, bookmarked := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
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
			bs, err := q.BookmarkedAmong(ctx, store.BookmarkedAmongParams{UserID: viewer, TweetIds: ids})
			if err != nil {
				return nil, fmt.Errorf("bookmarked among: %w", err)
			}
			for _, id := range ls {
				liked[id] = true
			}
			for _, id := range bs {
				bookmarked[id] = true
			}
			for _, id := range rs {
				retweeted[id] = true
			}
		}
	}

	// 釘選：一般貼文與被轉推的原文（與讀者無關）
	pinned := map[int64]bool{}
	{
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
			ps, err := q.PinnedAmong(ctx, ids)
			if err != nil {
				return nil, fmt.Errorf("pinned among: %w", err)
			}
			for _, id := range ps {
				pinned[id] = true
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
		for _, t := range quoted {
			authors = append(authors, t.AuthorID)
		}
		ids, err := q.BlockRelatedAmong(ctx, store.BlockRelatedAmongParams{UserID: viewer, UserIds: authors})
		if err != nil {
			return nil, fmt.Errorf("blocks: %w", err)
		}
		for _, id := range ids {
			hidden[id] = true
		}
	}

	// 受保護的作者：只有本人與追蹤者看得到（含被轉推的原文、被引用的貼文）。
	{
		var authors []int64
		for _, r := range rows {
			authors = append(authors, r.AuthorID)
		}
		for _, o := range origs {
			authors = append(authors, o.AuthorID)
		}
		for _, t := range quoted {
			authors = append(authors, t.AuthorID)
		}
		prot, err := s.hiddenProtected(ctx, q, viewer, authors)
		if err != nil {
			return nil, err
		}
		for id := range prot {
			hidden[id] = true
		}
		// 停權的帳號：對所有人隱藏
		sus, err := q.SuspendedAmong(ctx, authors)
		if err != nil {
			return nil, fmt.Errorf("suspended among: %w", err)
		}
		for _, id := range sus {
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
	for id := range quoted {
		withMedia = append(withMedia, id)
	}
	media, err := mediaOf(ctx, q, withMedia)
	if err != nil {
		return nil, err
	}
	polls, err := pollsOf(ctx, q, viewer, withMedia)
	if err != nil {
		return nil, err
	}
	now := s.now()
	pollFor := func(t store.Tweet) *Poll { return pollView(polls[t.ID], t.AuthorID, viewer, now) }

	quotedView := func(t store.Tweet) *View {
		if t.QuotedTweetID == 0 {
			return nil
		}
		qt, ok := quoted[t.QuotedTweetID]
		if !ok || hidden[qt.AuthorID] {
			return nil
		}
		return &View{Tweet: qt, Media: media[qt.ID], Poll: pollFor(qt)}
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		if hidden[r.AuthorID] {
			continue
		}
		if r.RetweetOfTweetID == 0 {
			out = append(out, View{Tweet: r, Liked: liked[r.ID], Retweeted: retweeted[r.ID], Bookmarked: bookmarked[r.ID], Pinned: pinned[r.ID], Media: media[r.ID], Poll: pollFor(r), Quoted: quotedView(r)})
			continue
		}
		o, ok := origs[r.RetweetOfTweetID]
		if !ok || hidden[o.AuthorID] {
			continue
		}
		out = append(out, View{Tweet: r, Original: &View{
			Tweet: o, Liked: liked[o.ID], Retweeted: retweeted[o.ID], Bookmarked: bookmarked[o.ID], Pinned: pinned[o.ID], Media: media[o.ID], Poll: pollFor(o), Quoted: quotedView(o),
		}})
	}
	s.linkMentions(ctx, out)
	return out, nil
}
