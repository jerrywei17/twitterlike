package service

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	MaxSearchQueryLen = 100
	MaxSearchTerms    = 10
)

// Search 搜尋 text 包含 query 中每個詞的貼文（不分大小寫，含回覆、不含轉推），最新在前。
// 以 # 開頭的詞只比對 #標籤（完全相符）。
// 與讀者之間有封鎖關係的作者由 hydrate 略過。
func (s *Service) Search(ctx context.Context, viewer int64, query string, pageSize int32, pageToken string) (Page, error) {
	terms, err := searchTerms(query)
	if err != nil {
		return Page{}, err
	}
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	tags := []string{}
	patterns := []string{}
	for _, t := range terms {
		if tag, ok := asHashtag(t); ok {
			tags = append(tags, tag)
		} else {
			patterns = append(patterns, "%"+escapeLike(t)+"%")
		}
	}
	q := store.New(s.pool)
	var rows []store.Tweet
	if len(tags) > 0 {
		rows, err = q.SearchTweetsByHashtags(ctx, store.SearchTweetsByHashtagsParams{
			BeforeID: cursor, Tags: tags, Patterns: patterns, MaxRows: limit + 1,
		})
	} else {
		rows, err = q.SearchTweets(ctx, store.SearchTweetsParams{
			BeforeID: cursor, First: patterns[0], Patterns: patterns[1:], MaxRows: limit + 1,
		})
	}
	if err != nil {
		return Page{}, fmt.Errorf("search tweets: %w", err)
	}
	return s.tweetPage(ctx, viewer, rows, limit, func(t store.Tweet) int64 { return t.ID })
}

// asHashtag 回傳整個詞是一個 #標籤時的小寫標籤（#123、# 這類不是標籤的詞當一般文字比對）。
func asHashtag(term string) (string, bool) {
	hs := FindHashtags(term)
	if len(hs) != 1 || hs[0].Start != 0 || int(hs[0].End) != utf8.RuneCountInString(term) {
		return "", false
	}
	return strings.ToLower(hs[0].Tag), true
}

// searchTerms 以空白切出不重複的詞（不分大小寫），最長的在前：最長的詞最有鑑別力，交給索引。
func searchTerms(query string) ([]string, error) {
	query = strings.TrimSpace(query)
	if query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > MaxSearchQueryLen {
		return nil, fmt.Errorf("%w: query must be 1-%d characters", ErrInvalidArgument, MaxSearchQueryLen)
	}
	var terms []string
	for _, f := range strings.Fields(query) {
		if !slices.ContainsFunc(terms, func(t string) bool { return strings.EqualFold(t, f) }) {
			terms = append(terms, f)
		}
	}
	if len(terms) > MaxSearchTerms {
		return nil, fmt.Errorf("%w: at most %d terms", ErrInvalidArgument, MaxSearchTerms)
	}
	slices.SortStableFunc(terms, func(a, b string) int { return utf8.RuneCountInString(b) - utf8.RuneCountInString(a) })
	return terms, nil
}

// escapeLike 跳脫 LIKE 的萬用字元（PostgreSQL 預設的跳脫字元是反斜線）。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
