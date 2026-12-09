package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

// Like 對貼文按讚（是轉推時改為原文）。已按讚時不動作。
func (s *Service) Like(ctx context.Context, userID, tweetID int64) error {
	likeID, err := s.ids.Next()
	if err != nil {
		return err
	}
	eventID, err := s.ids.Next()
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
		n, err := q.InsertLike(ctx, store.InsertLikeParams{TweetID: t.ID, UserID: userID, ID: likeID, CreatedAt: now})
		if isForeignKeyViolation(err) {
			return ErrNotFound // 貼文剛被刪除
		}
		if err != nil {
			return fmt.Errorf("insert like: %w", err)
		}
		if n == 0 {
			return nil // 已按讚
		}
		// 貼文在這之間被刪除時更新不到列：回滾。
		if n, err := q.AddLikeCount(ctx, store.AddLikeCountParams{ID: t.ID, Delta: 1}); err != nil {
			return fmt.Errorf("increment like count: %w", err)
		} else if n == 0 {
			return ErrNotFound
		}
		return s.enqueue(ctx, tx, eventID, userID, &eventsv1.TweetLiked{
			EventId: eventID, TweetId: t.ID, TweetAuthorId: t.AuthorID, UserId: userID, CreateTime: timestamppb.New(now),
		})
	})
}

// Unlike 取消按讚。未按讚、或貼文已刪除時不動作。
func (s *Service) Unlike(ctx context.Context, userID, tweetID int64) error {
	eventID, err := s.ids.Next()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := resolveOriginal(ctx, q, tweetID)
		if errors.Is(err, ErrNotFound) {
			return nil // 貼文已刪除，按讚隨之刪除
		}
		if err != nil {
			return err
		}
		n, err := q.DeleteLike(ctx, store.DeleteLikeParams{TweetID: t.ID, UserID: userID})
		if err != nil {
			return fmt.Errorf("delete like: %w", err)
		}
		if n == 0 {
			return nil
		}
		if _, err := q.AddLikeCount(ctx, store.AddLikeCountParams{ID: t.ID, Delta: -1}); err != nil {
			return fmt.Errorf("decrement like count: %w", err)
		}
		return s.enqueue(ctx, tx, eventID, userID, &eventsv1.TweetUnliked{
			EventId: eventID, TweetId: t.ID, TweetAuthorId: t.AuthorID, UserId: userID, CreateTime: timestamppb.New(now),
		})
	})
}

// Retweet 轉推（是轉推時改為原文）。已轉推時回傳既有的轉推。
func (s *Service) Retweet(ctx context.Context, userID, tweetID int64) (View, error) {
	rtID, err := s.ids.Next()
	if err != nil {
		return View{}, err
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return View{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	var row store.Tweet
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		o, err := resolveOriginal(ctx, q, tweetID)
		if err != nil {
			return err
		}
		if err := s.checkShareable(ctx, q, userID, o.AuthorID); err != nil {
			return err
		}
		n, err := q.InsertRetweet(ctx, store.InsertRetweetParams{
			ID: rtID, AuthorID: userID, CreatedAt: now, RetweetOfTweetID: o.ID, RetweetOfUserID: o.AuthorID,
		})
		if err != nil {
			return fmt.Errorf("insert retweet: %w", err)
		}
		if n == 0 { // 已轉推
			row, err = q.GetRetweet(ctx, store.GetRetweetParams{AuthorID: userID, TweetID: o.ID})
			return err
		}
		if n, err := q.AddRetweetCount(ctx, store.AddRetweetCountParams{ID: o.ID, Delta: 1}); err != nil {
			return fmt.Errorf("increment retweet count: %w", err)
		} else if n == 0 {
			return ErrNotFound // 原文剛被刪除
		}
		row = store.Tweet{
			ID: rtID, AuthorID: userID, CreatedAt: now, ConversationID: rtID,
			RetweetOfTweetID: o.ID, RetweetOfUserID: o.AuthorID,
		}
		return s.enqueue(ctx, tx, eventID, userID, &eventsv1.TweetCreated{
			EventId: eventID, TweetId: rtID, AuthorId: userID, CreateTime: timestamppb.New(now),
			ConversationId: rtID, RetweetOfTweetId: o.ID, RetweetOfUserId: o.AuthorID,
		})
	})
	if err != nil {
		return View{}, err
	}
	vs, err := s.hydrate(ctx, store.New(s.pool), userID, []store.Tweet{row})
	if err != nil {
		return View{}, err
	}
	if len(vs) == 0 {
		return View{}, ErrNotFound
	}
	return vs[0], nil
}

// Unretweet 取消轉推（tweetID 為原文；給轉推 ID 時改為其原文）。未轉推時不動作。
func (s *Service) Unretweet(ctx context.Context, userID, tweetID int64) error {
	eventID, err := s.ids.Next()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		origID := tweetID
		if t, err := q.GetTweet(ctx, tweetID); err == nil && t.RetweetOfTweetID != 0 {
			origID = t.RetweetOfTweetID
		}
		rtID, err := q.DeleteRetweet(ctx, store.DeleteRetweetParams{AuthorID: userID, TweetID: origID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("delete retweet: %w", err)
		}
		if _, err := q.AddRetweetCount(ctx, store.AddRetweetCountParams{ID: origID, Delta: -1}); err != nil {
			return fmt.Errorf("decrement retweet count: %w", err)
		}
		return s.enqueue(ctx, tx, eventID, userID, &eventsv1.TweetDeleted{
			EventId: eventID, TweetId: rtID, AuthorId: userID, DeleteTime: timestamppb.New(now),
		})
	})
}

// ListLiked 回傳 userID 按讚過的貼文，最近按讚的在前。
func (s *Service) ListLiked(ctx context.Context, viewer, userID int64, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	// 受保護帳號的「喜歡」也只有追蹤者看得到
	if err := s.checkCanSee(ctx, store.New(s.pool), viewer, userID); errors.Is(err, errSuspended) {
		return Page{}, nil
	} else if err != nil {
		return Page{}, err
	}
	rows, err := store.New(s.pool).ListLikedTweets(ctx, store.ListLikedTweetsParams{UserID: userID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list liked: %w", err)
	}
	var next string
	if len(rows) > int(limit) {
		rows = rows[:limit]
		next = pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].LikeID)
	}
	ts := make([]store.Tweet, len(rows))
	for i, r := range rows {
		ts[i] = r.Tweet
	}
	views, err := s.hydrate(ctx, store.New(s.pool), viewer, ts)
	if err != nil {
		return Page{}, err
	}
	return Page{Tweets: views, NextPageToken: next}, nil
}

// UserPage 是一頁使用者 ID。
type UserPage struct {
	UserIDs       []int64
	NextPageToken string
}

// ListLikingUsers 回傳對 tweetID 按讚的使用者，最近的在前。
func (s *Service) ListLikingUsers(ctx context.Context, viewer, tweetID int64, pageSize int32, pageToken string) (UserPage, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return UserPage{}, err
	}
	if err := s.checkTweetVisible(ctx, store.New(s.pool), viewer, tweetID); err != nil {
		return UserPage{}, err
	}
	rows, err := store.New(s.pool).ListLikingUsers(ctx, store.ListLikingUsersParams{TweetID: tweetID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return UserPage{}, fmt.Errorf("list liking users: %w", err)
	}
	ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
	for i, r := range rows {
		ids[i], cursors[i] = r.UserID, r.ID
	}
	return userPage(ids, cursors, limit), nil
}

// ListRetweetingUsers 回傳轉推 tweetID 的使用者，最近的在前。
func (s *Service) ListRetweetingUsers(ctx context.Context, viewer, tweetID int64, pageSize int32, pageToken string) (UserPage, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return UserPage{}, err
	}
	if err := s.checkTweetVisible(ctx, store.New(s.pool), viewer, tweetID); err != nil {
		return UserPage{}, err
	}
	rows, err := store.New(s.pool).ListRetweetingUsers(ctx, store.ListRetweetingUsersParams{TweetID: tweetID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return UserPage{}, fmt.Errorf("list retweeting users: %w", err)
	}
	ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
	for i, r := range rows {
		ids[i], cursors[i] = r.UserID, r.ID
	}
	return userPage(ids, cursors, limit), nil
}

func userPage(ids, cursors []int64, limit int32) UserPage {
	if len(ids) <= int(limit) {
		return UserPage{UserIDs: ids}
	}
	return UserPage{UserIDs: ids[:limit], NextPageToken: pagetoken.Encode(pageTokenPrefix, cursors[limit-1])}
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// checkNotBlocked 在 user 與 other 之間有封鎖關係（任一方向）時回傳 ErrBlocked。
func checkNotBlocked(ctx context.Context, q *store.Queries, user, other int64) error {
	if user == other {
		return nil
	}
	blocked, err := q.BlockedEitherWay(ctx, store.BlockedEitherWayParams{A: user, B: other})
	if err != nil {
		return fmt.Errorf("check block: %w", err)
	}
	if blocked {
		return ErrBlocked
	}
	return nil
}

// Block / Unblock 維護 graph 封鎖關係的副本（事件處理，冪等）。
func (s *Service) Block(ctx context.Context, blocker, blocked int64) error {
	return store.New(s.pool).InsertBlock(ctx, store.InsertBlockParams{BlockerID: blocker, BlockedID: blocked})
}

func (s *Service) Unblock(ctx context.Context, blocker, blocked int64) error {
	return store.New(s.pool).DeleteBlock(ctx, store.DeleteBlockParams{BlockerID: blocker, BlockedID: blocked})
}
