package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

// Bookmark 把貼文加入 userID 的書籤（是轉推時改為原文）。已加入時不動作。
// 書籤只有本人看得到：沒有計數、不發事件。
func (s *Service) Bookmark(ctx context.Context, userID, tweetID int64) error {
	id, err := s.ids.Next()
	if err != nil {
		return err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := resolveOriginal(ctx, q, tweetID)
		if err != nil {
			return err
		}
		if err := s.checkAccess(ctx, q, userID, t.AuthorID); err != nil {
			return err
		}
		_, err = q.InsertBookmark(ctx, store.InsertBookmarkParams{TweetID: t.ID, UserID: userID, ID: id, CreatedAt: now})
		if isForeignKeyViolation(err) {
			return ErrNotFound // 貼文剛被刪除
		}
		if err != nil {
			return fmt.Errorf("insert bookmark: %w", err)
		}
		return nil
	})
}

// Unbookmark 移除書籤（給轉推 ID 時改為原文）。未加入、或貼文已刪除時不動作。
func (s *Service) Unbookmark(ctx context.Context, userID, tweetID int64) error {
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := resolveOriginal(ctx, q, tweetID)
		if errors.Is(err, ErrNotFound) {
			return nil // 貼文已刪除，書籤隨之刪除
		}
		if err != nil {
			return err
		}
		if err := q.DeleteBookmark(ctx, store.DeleteBookmarkParams{UserID: userID, TweetID: t.ID}); err != nil {
			return fmt.Errorf("delete bookmark: %w", err)
		}
		return nil
	})
}

// ListBookmarked 回傳 userID 的書籤，最近加入的在前。與 userID 之間有封鎖關係的作者會被略過。
func (s *Service) ListBookmarked(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	q := store.New(s.pool)
	rows, err := q.ListBookmarkedTweets(ctx, store.ListBookmarkedTweetsParams{UserID: userID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list bookmarks: %w", err)
	}
	var next string
	if len(rows) > int(limit) {
		rows = rows[:limit]
		next = pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].BookmarkID)
	}
	ts := make([]store.Tweet, len(rows))
	for i, r := range rows {
		ts[i] = r.Tweet
	}
	views, err := s.hydrate(ctx, q, userID, ts)
	if err != nil {
		return Page{}, err
	}
	return Page{Tweets: views, NextPageToken: next}, nil
}
