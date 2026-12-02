// Package service 是 tweet 服務的業務邏輯，與傳輸層（Connect）無關。
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/pgxutil"
	"github.com/twitterlike/backend/services/tweet/internal/store"
)

const (
	MaxTextLen   = 280
	MaxBatchSize = 100

	// TopicTweetEvents 是 tweet 事件的 Kafka topic。
	TopicTweetEvents = "tweet.events.v1"
)

var (
	ErrNotFound        = errors.New("tweet not found")
	ErrInvalidArgument = errors.New("invalid argument")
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

// Create 建立貼文，並在同一交易寫入 TweetCreated 事件到 outbox。
func (s *Service) Create(ctx context.Context, authorID int64, text string) (store.Tweet, error) {
	if err := validateText(text); err != nil {
		return store.Tweet{}, err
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
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	payload, err := proto.Marshal(&eventsv1.TweetCreated{
		EventId:    eventID,
		TweetId:    t.ID,
		AuthorId:   t.AuthorID,
		CreateTime: timestamppb.New(t.CreatedAt),
	})
	if err != nil {
		return store.Tweet{}, fmt.Errorf("marshal event: %w", err)
	}

	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.CreateTweet(ctx, store.CreateTweetParams(t)); err != nil {
			return fmt.Errorf("insert tweet: %w", err)
		}
		if err := q.InsertOutbox(ctx, store.InsertOutboxParams{
			ID:      eventID,
			Topic:   TopicTweetEvents,
			Key:     []byte(strconv.FormatInt(authorID, 10)),
			Payload: payload,
		}); err != nil {
			return fmt.Errorf("insert outbox: %w", err)
		}
		return nil
	})
	if err != nil {
		return store.Tweet{}, err
	}
	return t, nil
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
