package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/services/user/internal/store"
)

const (
	MaxSearchQueryLen     = 100
	DefaultSearchPageSize = 20
	MaxSearchPageSize     = 50
	// MaxSearchResults 限制以 offset 分頁能翻到多深，避免深分頁的全表排序。
	MaxSearchResults = 500

	searchTokenPrefix = "us1:"
)

// SearchPage 是一頁搜尋結果。
type SearchPage struct {
	Profiles      []store.Profile
	NextPageToken string
}

// Search 搜尋 handle 或顯示名稱包含 query 的使用者（不分大小寫），相符程度高的在前。
func (s *Service) Search(ctx context.Context, query string, pageSize int32, pageToken string) (SearchPage, error) {
	term := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if term == "" || !utf8.ValidString(term) || utf8.RuneCountInString(term) > MaxSearchQueryLen {
		return SearchPage{}, fmt.Errorf("%w: query must be 1-%d characters", ErrInvalidArgument, MaxSearchQueryLen)
	}
	switch {
	case pageSize == 0:
		pageSize = DefaultSearchPageSize
	case pageSize < 0 || pageSize > MaxSearchPageSize:
		return SearchPage{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxSearchPageSize)
	}
	var offset int64
	if pageToken != "" {
		v, err := pagetoken.Decode(searchTokenPrefix, pageToken)
		if err != nil || v >= MaxSearchResults {
			return SearchPage{}, fmt.Errorf("%w: %w", ErrInvalidArgument, pagetoken.ErrInvalid)
		}
		offset = v
	}
	limit := min(int64(pageSize), MaxSearchResults-offset)
	rows, err := store.New(s.pool).SearchProfiles(ctx, store.SearchProfilesParams{
		Pattern: "%" + EscapeLike(term) + "%",
		Term:    term,
		Skip:    int32(offset),
		MaxRows: int32(limit + 1),
	})
	if err != nil {
		return SearchPage{}, fmt.Errorf("search profiles: %w", err)
	}
	var next string
	if int64(len(rows)) > limit {
		rows = rows[:limit]
		if end := offset + limit; end < MaxSearchResults {
			next = pagetoken.Encode(searchTokenPrefix, end)
		}
	}
	return SearchPage{Profiles: rows, NextPageToken: next}, nil
}

// EscapeLike 跳脫 LIKE 的萬用字元（PostgreSQL 預設的跳脫字元是反斜線）。
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
