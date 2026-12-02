// Package service 是 tweet 服務的業務邏輯，與傳輸層（Connect）無關。
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/outbox"
	"github.com/twitterlike/backend/libs/pagetoken"
	"github.com/twitterlike/backend/libs/pgxutil"
	"github.com/twitterlike/backend/services/tweet/internal/store"
)

const (
	MaxTextLen   = 280
	MaxBatchSize = 100

	DefaultPageSize = 20
	MaxPageSize     = 100

	// TopicTweetEvents 是 tweet 事件的 Kafka topic。
	TopicTweetEvents = "tweet.events.v1"
)

var (
	ErrNotFound         = errors.New("tweet not found")
	ErrInvalidArgument  = errors.New("invalid argument")
	ErrPermissionDenied = errors.New("not the author of this tweet")
)

// IDGenerator 產生全域唯一、依時間遞增的 ID（libs/idgen.Generator）。
type IDGenerator interface {
	Next() (int64, error)
}

type Service struct {
	pool *pgxpool.Pool
	ids  IDGenerator
	now  func() time.Time
}

func New(pool *pgxpool.Pool, ids IDGenerator) *Service {
	return &Service{pool: pool, ids: ids, now: time.Now}
}

// Create 建立貼文（inReplyTo 非 0 時為回覆），並在同一交易寫入 TweetCreated 事件到 outbox。
func (s *Service) Create(ctx context.Context, authorID int64, text string, inReplyTo int64) (store.Tweet, error) {
	if err := validateText(text); err != nil {
		return store.Tweet{}, err
	}
	if inReplyTo < 0 {
		return store.Tweet{}, fmt.Errorf("%w: invalid in_reply_to_tweet_id", ErrInvalidArgument)
	}
	tweetID, err := s.ids.Next()
	if err != nil {
		return store.Tweet{}, fmt.Errorf("generate tweet id: %w", err)
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return store.Tweet{}, fmt.Errorf("generate event id: %w", err)
	}

	t := store.Tweet{
		ID:       tweetID,
		AuthorID: authorID,
		Text:     text,
		// Postgres timestamptz 精度為微秒；先截斷，讓回傳值與之後讀到的一致。
		CreatedAt:      s.now().UTC().Truncate(time.Microsecond),
		ConversationID: tweetID,
	}
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if inReplyTo != 0 {
			parent, err := q.GetTweet(ctx, inReplyTo)
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: in_reply_to_tweet_id %d", ErrNotFound, inReplyTo)
			}
			if err != nil {
				return fmt.Errorf("get parent: %w", err)
			}
			t.InReplyToTweetID, t.InReplyToUserID, t.ConversationID = parent.ID, parent.AuthorID, parent.ConversationID
			if err := q.AddReplyCount(ctx, store.AddReplyCountParams{ID: parent.ID, Delta: 1}); err != nil {
				return fmt.Errorf("increment reply count: %w", err)
			}
		}
		if err := q.CreateTweet(ctx, store.CreateTweetParams{
			ID: t.ID, AuthorID: t.AuthorID, Text: t.Text, CreatedAt: t.CreatedAt,
			InReplyToTweetID: t.InReplyToTweetID, InReplyToUserID: t.InReplyToUserID, ConversationID: t.ConversationID,
		}); err != nil {
			return fmt.Errorf("insert tweet: %w", err)
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID:    eventID,
			Topic: TopicTweetEvents,
			Key:   []byte(strconv.FormatInt(authorID, 10)),
			Event: &eventsv1.TweetCreated{
				EventId:          eventID,
				TweetId:          t.ID,
				AuthorId:         t.AuthorID,
				CreateTime:       timestamppb.New(t.CreatedAt),
				InReplyToTweetId: t.InReplyToTweetID,
				InReplyToUserId:  t.InReplyToUserID,
				ConversationId:   t.ConversationID,
			},
		})
	})
	if err != nil {
		return store.Tweet{}, err
	}
	return t, nil
}

// Delete 刪除 callerID 自己的貼文，並發出 TweetDeleted。回覆不會一併刪除。
func (s *Service) Delete(ctx context.Context, callerID, id int64) error {
	eventID, err := s.ids.Next()
	if err != nil {
		return fmt.Errorf("generate event id: %w", err)
	}
	now := s.now().UTC()
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		t, err := q.GetTweet(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get tweet: %w", err)
		}
		if t.AuthorID != callerID {
			return ErrPermissionDenied
		}
		// 同時刪除兩次時，後到的交易在這裡讀不到列 → NOT_FOUND，不會重複扣回覆數。
		if _, err := q.DeleteTweet(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("delete tweet: %w", err)
		}
		if t.InReplyToTweetID != 0 { // 被回覆的貼文已刪除時不會更新任何列
			if err := q.AddReplyCount(ctx, store.AddReplyCountParams{ID: t.InReplyToTweetID, Delta: -1}); err != nil {
				return fmt.Errorf("decrement reply count: %w", err)
			}
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID:    eventID,
			Topic: TopicTweetEvents,
			Key:   []byte(strconv.FormatInt(t.AuthorID, 10)),
			Event: &eventsv1.TweetDeleted{EventId: eventID, TweetId: id, AuthorId: t.AuthorID, DeleteTime: timestamppb.New(now)},
		})
	})
}

// Page 是一頁貼文。
type Page struct {
	Tweets        []store.Tweet
	NextPageToken string
}

// ListByAuthor 回傳作者的貼文，最新在前。
func (s *Service) ListByAuthor(ctx context.Context, authorID int64, includeReplies bool, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	q := store.New(s.pool)
	var rows []store.Tweet
	if includeReplies {
		rows, err = q.ListUserTweets(ctx, store.ListUserTweetsParams{AuthorID: authorID, BeforeID: cursor, MaxRows: limit + 1})
	} else {
		rows, err = q.ListUserPosts(ctx, store.ListUserPostsParams{AuthorID: authorID, BeforeID: cursor, MaxRows: limit + 1})
	}
	if err != nil {
		return Page{}, fmt.Errorf("list user tweets: %w", err)
	}
	return page(rows, limit), nil
}

// ListReplies 回傳 tweetID 的直接回覆，最早在前。
func (s *Service) ListReplies(ctx context.Context, tweetID int64, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, 0)
	if err != nil {
		return Page{}, err
	}
	rows, err := store.New(s.pool).ListReplies(ctx, store.ListRepliesParams{TweetID: tweetID, AfterID: cursor, MaxRows: limit + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list replies: %w", err)
	}
	return page(rows, limit), nil
}

const (
	MaxRecentUsers   = 100
	MaxRecentPerUser = 200
	purgeBatchSize   = 1000
)

// RecentIDsByAuthors 回傳每位作者最新的貼文 ID（不含回覆，最新在前）；沒有貼文的作者不會出現。
func (s *Service) RecentIDsByAuthors(ctx context.Context, authorIDs []int64, perAuthor int32) (map[int64][]int64, error) {
	if len(authorIDs) > MaxRecentUsers {
		return nil, fmt.Errorf("%w: at most %d user ids", ErrInvalidArgument, MaxRecentUsers)
	}
	if perAuthor < 1 || perAuthor > MaxRecentPerUser {
		return nil, fmt.Errorf("%w: limit_per_user must be 1-%d", ErrInvalidArgument, MaxRecentPerUser)
	}
	out := map[int64][]int64{}
	if len(authorIDs) == 0 {
		return out, nil
	}
	rows, err := store.New(s.pool).RecentPostIDsByAuthors(ctx, store.RecentPostIDsByAuthorsParams{AuthorIds: authorIDs, PerAuthor: perAuthor})
	if err != nil {
		return nil, fmt.Errorf("recent ids: %w", err)
	}
	for _, r := range rows {
		out[r.AuthorID] = append(out[r.AuthorID], r.ID)
	}
	return out, nil
}

// DeleteAllByAuthor 刪除作者的所有貼文（帳號刪除時），並修正其回覆對象的回覆數。
// 每批一個交易，避免大帳號產生超大交易；中途失敗重試時從剩下的繼續（冪等）。
// 不逐則發出 TweetDeleted：消費端應處理 UserDeleted。
func (s *Service) DeleteAllByAuthor(ctx context.Context, authorID int64) (int, error) {
	total := 0
	for {
		var n int
		err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			parents, err := q.DeleteTweetsOfAuthor(ctx, store.DeleteTweetsOfAuthorParams{AuthorID: authorID, MaxRows: purgeBatchSize})
			if err != nil {
				return fmt.Errorf("delete tweets: %w", err)
			}
			n = len(parents)
			counts := map[int64]int64{}
			for _, p := range parents {
				if p != 0 {
					counts[p]++
				}
			}
			if len(counts) == 0 {
				return nil
			}
			ids, ns := make([]int64, 0, len(counts)), make([]int64, 0, len(counts))
			for id, c := range counts {
				ids, ns = append(ids, id), append(ns, c)
			}
			return q.SubtractReplyCounts(ctx, store.SubtractReplyCountsParams{AuthorID: authorID, Ids: ids, Counts: ns})
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < purgeBatchSize {
			return total, nil
		}
	}
}

const pageTokenPrefix = "tw1:"

// pageArgs 驗證分頁參數；沒有 token 時游標為 start。
func pageArgs(pageSize int32, pageToken string, start int64) (limit int32, cursor int64, err error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return 0, 0, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	if pageToken == "" {
		return pageSize, start, nil
	}
	cursor, err = pagetoken.Decode(pageTokenPrefix, pageToken)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return pageSize, cursor, nil
}

// page 截斷多取的一筆；有多的就以本頁最後一筆的 ID 作為下一頁游標。
func page(rows []store.Tweet, limit int32) Page {
	if len(rows) <= int(limit) {
		return Page{Tweets: rows}
	}
	rows = rows[:limit]
	return Page{Tweets: rows, NextPageToken: pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].ID)}
}

// Get 取得單則貼文。
func (s *Service) Get(ctx context.Context, id int64) (store.Tweet, error) {
	t, err := store.New(s.pool).GetTweet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Tweet{}, ErrNotFound
	}
	if err != nil {
		return store.Tweet{}, fmt.Errorf("get tweet: %w", err)
	}
	return t, nil
}

// BatchGet 依 ids 順序回傳找得到的貼文；重複的 ID 只回傳一次。
func (s *Service) BatchGet(ctx context.Context, ids []int64) ([]store.Tweet, error) {
	if len(ids) > MaxBatchSize {
		return nil, fmt.Errorf("%w: at most %d ids", ErrInvalidArgument, MaxBatchSize)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := store.New(s.pool).GetTweetsByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get tweets: %w", err)
	}
	byID := make(map[int64]store.Tweet, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := make([]store.Tweet, 0, len(rows))
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			out = append(out, t)
			delete(byID, id)
		}
	}
	return out, nil
}

func validateText(text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: text is empty", ErrInvalidArgument)
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("%w: text is not valid UTF-8", ErrInvalidArgument)
	}
	if n := utf8.RuneCountInString(text); n > MaxTextLen {
		return fmt.Errorf("%w: text has %d characters, max %d", ErrInvalidArgument, n, MaxTextLen)
	}
	return nil
}
