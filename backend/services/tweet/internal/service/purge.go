package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const purgeBatchSize = 1000

// PurgeResult 是刪除帳號時清除的資料量。
type PurgeResult struct {
	Tweets, RetweetsOfUser, Likes, Bookmarks int
}

// DeleteAllByAuthor 在帳號刪除時清除該使用者在 tweet 服務的所有資料：
// 他的貼文（含轉推、回覆）、別人對他貼文的轉推、他的按讚與書籤，並修正相關計數。
//
// 先寫入墓碑（之後他的寫入一律被拒），再分批刪除，每批一個交易；中途失敗重試時從剩下的繼續（冪等）。
// 不逐則發出 TweetDeleted：消費端應處理 UserDeleted。
func (s *Service) DeleteAllByAuthor(ctx context.Context, userID int64) (PurgeResult, error) {
	var res PurgeResult
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, userID) }); err != nil {
		return res, err
	}
	steps := []struct {
		count *int
		batch func(*store.Queries) (int, error)
	}{
		{&res.Tweets, func(q *store.Queries) (int, error) {
			rows, err := q.DeleteTweetsOfAuthor(ctx, store.DeleteTweetsOfAuthorParams{AuthorID: userID, MaxRows: purgeBatchSize})
			if err != nil {
				return 0, fmt.Errorf("delete tweets: %w", err)
			}
			replies, retweets, quotes := map[int64]int64{}, map[int64]int64{}, map[int64]int64{}
			for _, r := range rows {
				if r.QuotedTweetID != 0 {
					quotes[r.QuotedTweetID]++
				}
				if r.InReplyToTweetID != 0 {
					replies[r.InReplyToTweetID]++
				}
				if r.RetweetOfTweetID != 0 {
					retweets[r.RetweetOfTweetID]++
				}
			}
			if ids, ns := unzip(replies); len(ids) > 0 {
				if err := q.SubtractReplyCounts(ctx, store.SubtractReplyCountsParams{AuthorID: userID, Ids: ids, Counts: ns}); err != nil {
					return 0, err
				}
			}
			if ids, ns := unzip(retweets); len(ids) > 0 {
				if err := q.SubtractRetweetCounts(ctx, store.SubtractRetweetCountsParams{AuthorID: userID, Ids: ids, Counts: ns}); err != nil {
					return 0, err
				}
			}
			if ids, ns := unzip(quotes); len(ids) > 0 {
				if err := q.SubtractQuoteCounts(ctx, store.SubtractQuoteCountsParams{AuthorID: userID, Ids: ids, Counts: ns}); err != nil {
					return 0, err
				}
			}
			return len(rows), nil
		}},
		{&res.RetweetsOfUser, func(q *store.Queries) (int, error) {
			n, err := q.DeleteRetweetsOfUser(ctx, store.DeleteRetweetsOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
			return int(n), err
		}},
		{&res.Likes, func(q *store.Queries) (int, error) {
			tweetIDs, err := q.DeleteLikesOfUser(ctx, store.DeleteLikesOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
			if err != nil {
				return 0, fmt.Errorf("delete likes: %w", err)
			}
			counts := map[int64]int64{}
			for _, id := range tweetIDs {
				counts[id]++
			}
			if ids, ns := unzip(counts); len(ids) > 0 {
				if err := q.SubtractLikeCounts(ctx, store.SubtractLikeCountsParams{Ids: ids, Counts: ns}); err != nil {
					return 0, err
				}
			}
			return len(tweetIDs), nil
		}},
		{&res.Bookmarks, func(q *store.Queries) (int, error) {
			n, err := q.DeleteBookmarksOfUser(ctx, store.DeleteBookmarksOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
			if err != nil {
				return 0, fmt.Errorf("delete bookmarks: %w", err)
			}
			return int(n), nil
		}},
		{new(int), func(q *store.Queries) (int, error) {
			n, err := q.DeletePollVotesOfUser(ctx, store.DeletePollVotesOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
			return int(n), err
		}},
		{new(int), func(q *store.Queries) (int, error) {
			return 0, q.DeleteBlocksOfUser(ctx, userID)
		}},
		{new(int), func(q *store.Queries) (int, error) {
			return 0, q.DeleteProtected(ctx, userID)
		}},
		{new(int), func(q *store.Queries) (int, error) {
			return 0, q.DeleteSuspended(ctx, userID)
		}},
	}
	for _, step := range steps {
		for {
			var n int
			err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
				var err error
				n, err = step.batch(store.New(tx))
				return err
			})
			if err != nil {
				return res, err
			}
			*step.count += n
			if n < purgeBatchSize {
				break
			}
		}
	}
	return res, nil
}

func unzip(m map[int64]int64) (ids, counts []int64) {
	for id, c := range m {
		ids, counts = append(ids, id), append(counts, c)
	}
	return ids, counts
}
