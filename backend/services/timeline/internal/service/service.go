// Package service 組裝首頁 timeline：合併 Redis 中的推送結果與大帳號近期貼文，再向 tweet、user 取資料。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	timelinev1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100 // tweet / user 批次上限
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUpstream        = errors.New("upstream unavailable")
)

type Graph interface {
	ListPopularFollowing(context.Context, *graphv1.ListPopularFollowingRequest) (*graphv1.ListPopularFollowingResponse, error)
	FilterHiddenUsers(context.Context, *graphv1.FilterHiddenUsersRequest) (*graphv1.FilterHiddenUsersResponse, error)
}

type Tweets interface {
	BatchGetTweets(context.Context, *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error)
}

type Users interface {
	BatchGetProfiles(context.Context, *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error)
}

type Service struct {
	store              *store.Store
	graph              Graph
	tweets             Tweets
	users              Users
	rebuild            *rebuild.Rebuilder
	celebrityThreshold int64
	lists              Lists
}

func New(st *store.Store, graph Graph, tweets Tweets, users Users, rb *rebuild.Rebuilder, celebrityThreshold int64) *Service {
	return &Service{store: st, graph: graph, tweets: tweets, users: users, rebuild: rb, celebrityThreshold: celebrityThreshold}
}

type Page struct {
	Items         []*timelinev1.TimelineItem
	NextPageToken string
}

func (s *Service) Home(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	var before int64
	if pageToken != "" {
		var err error
		if before, err = decodePageToken(pageToken); err != nil {
			return Page{}, err
		}
	}

	keys := []string{store.HomeKey(userID)}
	// 大帳號的貼文不推送，讀取時合併。graph 故障時降級：只回傳已推送的內容。
	pop, err := s.graph.ListPopularFollowing(ctx, &graphv1.ListPopularFollowingRequest{UserId: userID, MinFollowersCount: s.celebrityThreshold})
	if err != nil {
		slog.WarnContext(ctx, "list popular following failed; serving pushed timeline only", "err", err)
	}
	for _, id := range pop.GetUserIds() {
		keys = append(keys, store.UserKey(id))
	}
	s.ensureComplete(ctx, userID, pop.GetUserIds(), keys)

	ids, err := s.store.Page(ctx, keys, before, int64(pageSize)+1) // 多取一筆判斷是否有下一頁
	if err != nil {
		return Page{}, fmt.Errorf("%w: redis: %w", ErrUpstream, err)
	}
	var next string
	if len(ids) > int(pageSize) {
		ids = ids[:pageSize]
		next = encodePageToken(ids[len(ids)-1])
	}
	items, err := s.hydrate(ctx, userID, ids)
	if err != nil {
		return Page{}, err
	}
	return Page{Items: items, NextPageToken: next}, nil
}

// ensureComplete 重建沒有完整標記的首頁與大帳號近期貼文（新使用者第一次讀取、或 Redis 遺失資料後）。
// 重建失敗時降級：用現有內容回應，下次讀取再試。
func (s *Service) ensureComplete(ctx context.Context, userID int64, popular []int64, keys []string) {
	done, err := s.store.Complete(ctx, keys...)
	if err != nil {
		slog.WarnContext(ctx, "check timeline completeness failed", "err", err)
		return
	}
	if !done[0] {
		if err := s.rebuild.Home(ctx, userID); err != nil {
			slog.WarnContext(ctx, "rebuild home timeline failed", "user_id", userID, "err", err)
		}
	}
	var missing []int64
	for i, ok := range done[1:] {
		if !ok {
			missing = append(missing, popular[i])
		}
	}
	if err := s.rebuild.UserLists(ctx, missing); err != nil {
		slog.WarnContext(ctx, "rebuild recent tweets failed", "err", err)
	}
}

// hydrate 依 ids 順序組出貼文與作者；已刪除的貼文或作者會被略過。
// hydrate 組出首頁項目。略過已刪除的貼文、作者，以及讀者封鎖、靜音或被封鎖的作者（含被轉推的原文作者）。
func (s *Service) hydrate(ctx context.Context, userID int64, ids []int64) ([]*timelinev1.TimelineItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tr, err := s.tweets.BatchGetTweets(ctx, &tweetv1.BatchGetTweetsRequest{Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("%w: tweets: %w", ErrUpstream, err)
	}
	tweets := make(map[int64]*tweetv1.Tweet, len(tr.GetTweets()))
	var authors []int64
	seen := map[int64]bool{}
	addAuthor := func(id int64) {
		if !seen[id] {
			seen[id] = true
			authors = append(authors, id)
		}
	}
	for _, t := range tr.GetTweets() {
		tweets[t.GetId()] = t
		addAuthor(t.GetAuthorId())
		if o := t.GetRetweetedTweet(); o != nil {
			addAuthor(o.GetAuthorId())
		}
		if q := shownTweet(t).GetQuotedTweet(); q != nil {
			addAuthor(q.GetAuthorId())
		}
	}
	// 封鎖在 tweet 服務已過濾；這裡主要處理靜音（未登入時沒有）。graph 故障時降級為不過濾。
	hidden := map[int64]bool{}
	if len(authors) > 0 && userID != 0 {
		hr, err := s.graph.FilterHiddenUsers(ctx, &graphv1.FilterHiddenUsersRequest{UserId: userID, UserIds: authors})
		if err != nil {
			slog.WarnContext(ctx, "filter hidden users failed; not filtering muted authors", "err", err)
		}
		for _, id := range hr.GetHiddenUserIds() {
			hidden[id] = true
		}
	}
	profiles := map[int64]*userv1.Profile{}
	if len(authors) > 0 {
		pr, err := s.users.BatchGetProfiles(ctx, &userv1.BatchGetProfilesRequest{UserIds: authors})
		if err != nil {
			return nil, fmt.Errorf("%w: profiles: %w", ErrUpstream, err)
		}
		for _, p := range pr.GetProfiles() {
			profiles[p.GetUserId()] = p
		}
	}
	items := make([]*timelinev1.TimelineItem, 0, len(ids))
	shown := map[int64]bool{} // 同一則內容（原文與其轉推）在一頁中只出現一次，保留最新的那一則
	for _, id := range ids {
		t, ok := tweets[id]
		if !ok {
			continue
		}
		p, ok := profiles[t.GetAuthorId()]
		if !ok || hidden[t.GetAuthorId()] {
			continue
		}
		item := &timelinev1.TimelineItem{Tweet: t, Author: p}
		content := t.GetId()
		if o := t.GetRetweetedTweet(); o != nil {
			op, ok := profiles[o.GetAuthorId()]
			if !ok || hidden[o.GetAuthorId()] {
				continue
			}
			item.RetweetedTweetAuthor = op
			content = o.GetId()
		}
		// 被引用貼文的作者不做靜音過濾（只隱藏整則的作者）；查不到個人檔案時只是不附作者
		if q := shownTweet(t).GetQuotedTweet(); q != nil {
			item.QuotedTweetAuthor = profiles[q.GetAuthorId()]
		}
		if shown[content] {
			continue
		}
		shown[content] = true
		items = append(items, item)
	}
	return items, nil
}

const pageTokenPrefix = "t1:"

func encodePageToken(cursor int64) string { return pagetoken.Encode(pageTokenPrefix, cursor) }

func decodePageToken(tok string) (int64, error) {
	v, err := pagetoken.Decode(pageTokenPrefix, tok)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return v, nil
}

// shownTweet 是畫面上呈現內容的貼文：轉推時為原文。
func shownTweet(t *tweetv1.Tweet) *tweetv1.Tweet {
	if o := t.GetRetweetedTweet(); o != nil {
		return o
	}
	return t
}
