package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

// Pin 把 userID 自己的貼文釘選到個人頁，取代先前釘選的。轉推不能釘選。
func (s *Service) Pin(ctx context.Context, userID, tweetID int64) error {
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := q.GetTweet(ctx, tweetID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get tweet: %w", err)
		}
		if t.AuthorID != userID {
			return ErrPermissionDenied
		}
		if t.RetweetOfTweetID != 0 {
			return fmt.Errorf("%w: cannot pin a retweet", ErrInvalidArgument)
		}
		err = q.UpsertPinnedTweet(ctx, store.UpsertPinnedTweetParams{UserID: userID, TweetID: t.ID})
		if isForeignKeyViolation(err) {
			return ErrNotFound // 貼文剛被刪除
		}
		if err != nil {
			return fmt.Errorf("pin tweet: %w", err)
		}
		return nil
	})
}

// Unpin 取消釘選 tweetID。目前釘選的不是這則時不動作。
func (s *Service) Unpin(ctx context.Context, userID, tweetID int64) error {
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		if err := store.New(tx).DeletePinnedTweet(ctx, store.DeletePinnedTweetParams{UserID: userID, TweetID: tweetID}); err != nil {
			return fmt.Errorf("unpin tweet: %w", err)
		}
		return nil
	})
}

// pinnedOf 回傳 authorID 釘選的貼文（以 viewer 的角度）；沒有釘選、或作者與讀者之間有封鎖關係時為 nil。
func (s *Service) pinnedOf(ctx context.Context, q *store.Queries, viewer, authorID int64) (*View, error) {
	t, err := q.GetPinnedTweet(ctx, authorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get pinned tweet: %w", err)
	}
	vs, err := s.hydrate(ctx, q, viewer, []store.Tweet{t})
	if err != nil || len(vs) == 0 {
		return nil, err
	}
	return &vs[0], nil
}
