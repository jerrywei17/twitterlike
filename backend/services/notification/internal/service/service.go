// Package service 是 notification 服務的業務邏輯：由事件產生／移除通知，並提供列表與已讀狀態。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	notificationv1 "github.com/twitterlike/backend/gen/twitterlike/notification/v1"
	tweetv1 "github.com/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/twitterlike/backend/libs/pagetoken"
	"github.com/twitterlike/backend/libs/tombstone"
	"github.com/twitterlike/backend/services/notification/internal/store"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100 // tweet / user 批次上限
	MaxUnreadCount  = 999
	purgeBatchSize  = 1000
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUpstream        = errors.New("upstream unavailable")
)

type Tweets interface {
	BatchGetTweets(context.Context, *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error)
}

type Users interface {
	BatchGetProfiles(context.Context, *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error)
}

type Service struct {
	pool   *pgxpool.Pool
	tweets Tweets
	users  Users
}

func New(pool *pgxpool.Pool, tweets Tweets, users Users) *Service {
	return &Service{pool: pool, tweets: tweets, users: users}
}

// Event 是產生一則通知所需的資料。
type Event struct {
	ID            int64 // 事件 ID，作為通知 ID
	Recipient     int64
	Type          notificationv1.NotificationType
	Actor         int64
	TweetID       int64
	SourceTweetID int64
	Time          time.Time
}

// Notify 建立通知（冪等）。自己對自己的行為、或任一方帳號已刪除時不建立。
func (s *Service) Notify(ctx context.Context, e Event) error {
	if e.Recipient == e.Actor || e.Recipient == 0 {
		return nil
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, e.Recipient, e.Actor); errors.Is(err, tombstone.ErrUserDeleted) {
			return nil
		} else if err != nil {
			return err
		}
		q := store.New(tx)
		if hidden, err := q.IsHidden(ctx, store.IsHiddenParams{UserID: e.Recipient, ActorID: e.Actor}); err != nil || hidden {
			return err
		}
		return q.InsertNotification(ctx, store.InsertNotificationParams{
			ID: e.ID, RecipientID: e.Recipient, Type: int16(e.Type), ActorID: e.Actor,
			TweetID: e.TweetID, SourceTweetID: e.SourceTweetID, CreatedAt: e.Time.UTC(),
		})
	})
}

// Retract 移除通知（取消按讚、取消追蹤）。
func (s *Service) Retract(ctx context.Context, recipient int64, typ notificationv1.NotificationType, actor, tweetID int64) error {
	return store.New(s.pool).DeleteNotification(ctx, store.DeleteNotificationParams{
		RecipientID: recipient, Type: int16(typ), ActorID: actor, TweetID: tweetID,
	})
}

// RetractTweet 移除與某則貼文相關的所有通知（貼文刪除、取消轉推）。
func (s *Service) RetractTweet(ctx context.Context, tweetID int64) error {
	return store.New(s.pool).DeleteNotificationsForTweet(ctx, tweetID)
}

// DeleteUser 帳號刪除：寫入墓碑後，分批刪除他收到與他造成的通知。
func (s *Service) DeleteUser(ctx context.Context, userID int64) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, userID) }); err != nil {
		return err
	}
	q := store.New(s.pool)
	for {
		n, err := q.DeleteNotificationsOfUser(ctx, store.DeleteNotificationsOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
		if err != nil {
			return err
		}
		if n < purgeBatchSize {
			break
		}
	}
	if err := q.DeleteHiddenOfUser(ctx, userID); err != nil {
		return err
	}
	if err := q.DeleteSuspended(ctx, userID); err != nil {
		return err
	}
	return q.DeleteReadState(ctx, userID)
}

// SetSuspended 維護 auth 停權狀態的副本（事件處理，冪等）。受影響收件者的未讀數由 trigger 通知（見 migrations/00004）。
func (s *Service) SetSuspended(ctx context.Context, userID int64, suspended bool) error {
	q := store.New(s.pool)
	if suspended {
		return q.InsertSuspended(ctx, userID)
	}
	return q.DeleteSuspended(ctx, userID)
}

// hidden_actors.reason
const (
	reasonBlocking  = 1
	reasonBlockedBy = 2
	reasonMuting    = 3
)

// Block：blocker 封鎖 blocked。雙方不再收到對方造成的通知，既有的也一併刪除。
func (s *Service) Block(ctx context.Context, blocker, blocked int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.InsertHidden(ctx, store.InsertHiddenParams{UserID: blocker, ActorID: blocked, Reason: reasonBlocking}); err != nil {
			return err
		}
		if err := q.InsertHidden(ctx, store.InsertHiddenParams{UserID: blocked, ActorID: blocker, Reason: reasonBlockedBy}); err != nil {
			return err
		}
		return q.DeleteNotificationsBetween(ctx, store.DeleteNotificationsBetweenParams{A: blocker, B: blocked})
	})
}

func (s *Service) Unblock(ctx context.Context, blocker, blocked int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.DeleteHidden(ctx, store.DeleteHiddenParams{UserID: blocker, ActorID: blocked, Reason: reasonBlocking}); err != nil {
			return err
		}
		return q.DeleteHidden(ctx, store.DeleteHiddenParams{UserID: blocked, ActorID: blocker, Reason: reasonBlockedBy})
	})
}

// Mute：muter 不再看到 muted 造成的通知（既有的保留，解除靜音後恢復顯示）。
func (s *Service) Mute(ctx context.Context, muter, muted int64) error {
	return store.New(s.pool).InsertHidden(ctx, store.InsertHiddenParams{UserID: muter, ActorID: muted, Reason: reasonMuting})
}

func (s *Service) Unmute(ctx context.Context, muter, muted int64) error {
	return store.New(s.pool).DeleteHidden(ctx, store.DeleteHiddenParams{UserID: muter, ActorID: muted, Reason: reasonMuting})
}

// Page 是一頁通知。
type Page struct {
	Notifications []*notificationv1.Notification
	NextPageToken string
}

const pageTokenPrefix = "n1:"

// List 回傳 userID 的通知，最新在前；行為者或貼文已刪除的通知會被略過。
func (s *Service) List(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	before := int64(math.MaxInt64)
	if pageToken != "" {
		var err error
		if before, err = pagetoken.Decode(pageTokenPrefix, pageToken); err != nil {
			return Page{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
		}
	}
	q := store.New(s.pool)
	rows, err := q.ListNotifications(ctx, store.ListNotificationsParams{RecipientID: userID, BeforeID: before, MaxRows: pageSize + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	var next string
	if len(rows) > int(pageSize) {
		rows = rows[:pageSize]
		next = pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].ID)
	}
	lastRead, err := q.GetLastReadID(ctx, userID)
	if err != nil {
		return Page{}, fmt.Errorf("last read: %w", err)
	}
	items, err := s.hydrate(ctx, rows, lastRead)
	if err != nil {
		return Page{}, err
	}
	return Page{Notifications: items, NextPageToken: next}, nil
}

func (s *Service) hydrate(ctx context.Context, rows []store.Notification, lastRead int64) ([]*notificationv1.Notification, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	var actors, tweetIDs []int64
	seenA, seenT := map[int64]bool{}, map[int64]bool{}
	for _, r := range rows {
		if !seenA[r.ActorID] {
			seenA[r.ActorID] = true
			actors = append(actors, r.ActorID)
		}
		if r.TweetID != 0 && !seenT[r.TweetID] {
			seenT[r.TweetID] = true
			tweetIDs = append(tweetIDs, r.TweetID)
		}
	}
	profiles := map[int64]*userv1.Profile{}
	pr, err := s.users.BatchGetProfiles(ctx, &userv1.BatchGetProfilesRequest{UserIds: actors})
	if err != nil {
		return nil, fmt.Errorf("%w: profiles: %w", ErrUpstream, err)
	}
	for _, p := range pr.GetProfiles() {
		profiles[p.GetUserId()] = p
	}
	tweets := map[int64]*tweetv1.Tweet{}
	if len(tweetIDs) > 0 {
		tr, err := s.tweets.BatchGetTweets(ctx, &tweetv1.BatchGetTweetsRequest{Ids: tweetIDs})
		if err != nil {
			return nil, fmt.Errorf("%w: tweets: %w", ErrUpstream, err)
		}
		for _, t := range tr.GetTweets() {
			tweets[t.GetId()] = t
		}
	}
	out := make([]*notificationv1.Notification, 0, len(rows))
	for _, r := range rows {
		actor, ok := profiles[r.ActorID]
		if !ok {
			continue
		}
		n := &notificationv1.Notification{
			Id: r.ID, Type: notificationv1.NotificationType(r.Type), Actor: actor,
			CreateTime: timestamppb.New(r.CreatedAt), Read: r.ID <= lastRead,
		}
		if r.TweetID != 0 {
			if n.Tweet, ok = tweets[r.TweetID]; !ok {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// UnreadCount 回傳未讀通知數（上限 MaxUnreadCount）。
func (s *Service) UnreadCount(ctx context.Context, userID int64) (int64, error) {
	q := store.New(s.pool)
	lastRead, err := q.GetLastReadID(ctx, userID)
	if err != nil {
		return 0, err
	}
	return q.CountUnread(ctx, store.CountUnreadParams{RecipientID: userID, LastReadID: lastRead, MaxCount: MaxUnreadCount})
}

// MarkRead 把 id <= upToID 的通知標示為已讀；upToID 為 0 時全部。已讀位置只會前進。
func (s *Service) MarkRead(ctx context.Context, userID, upToID int64) error {
	if upToID < 0 {
		return fmt.Errorf("%w: up_to_id must be >= 0", ErrInvalidArgument)
	}
	q := store.New(s.pool)
	if upToID == 0 {
		var err error
		if upToID, err = q.LatestNotificationID(ctx, userID); err != nil || upToID == 0 {
			return err
		}
	}
	if err := q.AdvanceLastRead(ctx, store.AdvanceLastReadParams{UserID: userID, LastReadID: upToID}); err != nil {
		return err
	}
	slog.DebugContext(ctx, "notifications marked read", "user_id", userID, "up_to_id", upToID)
	return nil
}
