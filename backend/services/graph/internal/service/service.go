// Package service 是 graph 服務的業務邏輯：追蹤關係與追蹤數。
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/store"
)

const (
	MaxFollowing        = 5000 // 每人最多追蹤人數（防止垃圾帳號大量追蹤）
	DefaultPageSize     = 50
	MaxPageSize         = 200
	MaxRelationshipsReq = 100
	MaxBlocks           = 10000
	MaxMutes            = 10000
	MaxFilterHidden     = 200

	TopicGraphEvents = "graph.events.v1"
)

var (
	ErrNotFound        = errors.New("user not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrFollowLimit     = fmt.Errorf("following limit of %d reached", MaxFollowing)
	ErrBlockLimit      = fmt.Errorf("block limit of %d reached", MaxBlocks)
	ErrMuteLimit       = fmt.Errorf("mute limit of %d reached", MaxMutes)
	// ErrBlocked：雙方之間有封鎖關係。
	ErrBlocked = errors.New("blocked")
	// ErrProtected：受保護的帳號，呼叫者不是本人也不是追蹤者。
	ErrProtected = errors.New("account is protected")
	// ErrUserDeleted：呼叫者的帳號已刪除（尚未過期的 access token）。
	ErrUserDeleted = tombstone.ErrUserDeleted
)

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

// Follow 同 FollowOrRequest，不回傳是否只是送出請求。
func (s *Service) Follow(ctx context.Context, follower, followee int64) error {
	_, err := s.FollowOrRequest(ctx, follower, followee)
	return err
}

// FollowOrRequest 建立 follower → followee 的追蹤關係。已追蹤時不動作（冪等）。
// followee 是受保護的帳號時改為送出追蹤請求（已送出時不動作），requested 為 true。
func (s *Service) FollowOrRequest(ctx context.Context, follower, followee int64) (requested bool, err error) {
	if follower == followee {
		return false, fmt.Errorf("%w: cannot follow yourself", ErrInvalidArgument)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, follower); err != nil {
			return err
		}
		// 對象已刪除時視為不存在；共享鎖確保它不會在本交易 commit 前被清除而留下孤兒關係。
		if err := tombstone.Guard(ctx, tx, followee); errors.Is(err, tombstone.ErrUserDeleted) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		q := store.New(tx)
		known, err := q.IsKnownUser(ctx, followee)
		if err != nil {
			return fmt.Errorf("check user: %w", err)
		}
		if !known {
			return ErrNotFound
		}
		// 鎖順序：受保護的標記 → 這對使用者（與 UpdatePrivacy 一致）
		protected, err := q.LockProtected(ctx, followee)
		if err != nil {
			return fmt.Errorf("check protected: %w", err)
		}
		if err := q.LockPair(ctx, store.LockPairParams{A: follower, B: followee}); err != nil {
			return err
		}
		if blocked, err := q.BlockedEitherWay(ctx, store.BlockedEitherWayParams{A: follower, B: followee}); err != nil {
			return fmt.Errorf("check block: %w", err)
		} else if blocked {
			return ErrBlocked
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if protected {
			if following, err := q.IsFollowing(ctx, store.IsFollowingParams{FollowerID: follower, FolloweeID: followee}); err != nil {
				return fmt.Errorf("check following: %w", err)
			} else if following {
				return nil
			}
			requested = true
			n, err := q.InsertFollowRequest(ctx, store.InsertFollowRequestParams{RequesterID: follower, TargetID: followee, ID: id, CreatedAt: now})
			if err != nil {
				return fmt.Errorf("insert follow request: %w", err)
			}
			if n == 0 {
				return nil // 已送出
			}
			return s.enqueue(ctx, tx, follower, func(eventID int64) proto.Message {
				return &eventsv1.FollowRequested{EventId: eventID, RequesterId: follower, TargetId: followee, CreateTime: timestamppb.New(now)}
			})
		}
		return s.follow(ctx, tx, follower, followee, id, now, false)
	})
	return requested, err
}

// follow 在 tx 中建立追蹤關係、更新計數並發出 UserFollowed；已追蹤時不動作。呼叫者須已檢查封鎖並持有這對使用者的鎖。
// fromRequest：由核准追蹤請求而建立。
func (s *Service) follow(ctx context.Context, tx pgx.Tx, follower, followee, id int64, now time.Time, fromRequest bool) error {
	q := store.New(tx)
	n, err := q.InsertFollow(ctx, store.InsertFollowParams{FollowerID: follower, FolloweeID: followee, ID: id, CreatedAt: now})
	if err != nil {
		return fmt.Errorf("insert follow: %w", err)
	}
	if n == 0 {
		return nil // 已追蹤
	}
	if err := adjustCounts(ctx, q, follower, followee, +1); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, follower, func(eventID int64) proto.Message {
		return &eventsv1.UserFollowed{
			EventId: eventID, FollowerId: follower, FolloweeId: followee, CreateTime: timestamppb.New(now), FromRequest: fromRequest,
		}
	})
}

// Unfollow 解除追蹤，並取消尚未核准的追蹤請求。未追蹤時不動作（冪等）。
func (s *Service) Unfollow(ctx context.Context, follower, followee int64) error {
	now := s.now().UTC()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, follower); err != nil {
			return err
		}
		if err := s.removeFollowRequest(ctx, tx, follower, followee, now); err != nil {
			return err
		}
		return s.unfollow(ctx, tx, follower, followee, now)
	})
}

// unfollow 在 tx 中解除追蹤、修正計數並發出 UserUnfollowed；未追蹤時不動作。
func (s *Service) unfollow(ctx context.Context, tx pgx.Tx, follower, followee int64, now time.Time) error {
	q := store.New(tx)
	n, err := q.DeleteFollow(ctx, store.DeleteFollowParams{FollowerID: follower, FolloweeID: followee})
	if err != nil {
		return fmt.Errorf("delete follow: %w", err)
	}
	if n == 0 {
		return nil
	}
	if err := adjustCounts(ctx, q, follower, followee, -1); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, follower, func(eventID int64) proto.Message {
		return &eventsv1.UserUnfollowed{EventId: eventID, FollowerId: follower, FolloweeId: followee, CreateTime: timestamppb.New(now)}
	})
}

// adjustCounts 更新雙方計數。固定依 user_id 由小到大更新，避免 A↔B 同時互相追蹤時死結。
func adjustCounts(ctx context.Context, q *store.Queries, follower, followee, delta int64) error {
	following := func() error {
		n, err := q.AddFollowingCount(ctx, store.AddFollowingCountParams{UserID: follower, Delta: delta})
		if err != nil {
			return fmt.Errorf("update following count: %w", err)
		}
		if delta > 0 && n > MaxFollowing {
			return ErrFollowLimit
		}
		return nil
	}
	followers := func() error {
		if _, err := q.AddFollowersCount(ctx, store.AddFollowersCountParams{UserID: followee, Delta: delta}); err != nil {
			return fmt.Errorf("update followers count: %w", err)
		}
		return nil
	}
	steps := []func() error{following, followers}
	if followee < follower {
		steps[0], steps[1] = steps[1], steps[0]
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// enqueue 寫入 graph 事件；key 是 Kafka partition key（通常是行為者）。
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, key int64, build func(eventID int64) proto.Message) error {
	eventID, err := s.ids.Next()
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, outbox.Message{
		ID:    eventID,
		Topic: TopicGraphEvents,
		Key:   []byte(strconv.FormatInt(key, 10)),
		Event: build(eventID),
	})
}

// Page 是一頁使用者 ID。
type Page struct {
	UserIDs       []int64
	NextPageToken string
}

// ListFollowers 列出追蹤 userID 的人；受保護的帳號只有本人與追蹤者可以查看（viewer 為 0 表示未登入）。
func (s *Service) ListFollowers(ctx context.Context, viewer, userID int64, pageSize int32, pageToken string) (Page, error) {
	if err := s.checkVisible(ctx, viewer, userID); err != nil {
		return Page{}, err
	}
	return s.list(ctx, userID, true, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListFollowers(ctx, store.ListFollowersParams{UserID: userID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}

// ListFollowing 列出 userID 追蹤的人；受保護的帳號只有本人與追蹤者可以查看。
func (s *Service) ListFollowing(ctx context.Context, viewer, userID int64, pageSize int32, pageToken string) (Page, error) {
	if err := s.checkVisible(ctx, viewer, userID); err != nil {
		return Page{}, err
	}
	return s.list(ctx, userID, true, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListFollowing(ctx, store.ListFollowingParams{UserID: userID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}

type fetchFunc func(q *store.Queries, before int64, limit int32) (ids, cursors []int64, err error)

// list 回傳一頁使用者；checkKnown 時 userID 不存在回 ErrNotFound。
func (s *Service) list(ctx context.Context, userID int64, checkKnown bool, pageSize int32, pageToken string, fetch fetchFunc) (Page, error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	before := int64(math.MaxInt64)
	if pageToken != "" {
		var err error
		if before, err = decodePageToken(pageToken); err != nil {
			return Page{}, err
		}
	}
	q := store.New(s.pool)
	if checkKnown {
		if err := s.requireKnown(ctx, q, userID); err != nil {
			return Page{}, err
		}
	}
	ids, cursors, err := fetch(q, before, pageSize+1) // 多取一筆判斷是否有下一頁
	if err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	var next string
	if len(ids) > int(pageSize) {
		ids = ids[:pageSize]
		next = encodePageToken(cursors[pageSize-1])
	}
	return Page{UserIDs: ids, NextPageToken: next}, nil
}

// Counts 是追蹤數。
type Counts struct{ Followers, Following int64 }

func (s *Service) GetCounts(ctx context.Context, userID int64) (Counts, error) {
	q := store.New(s.pool)
	if err := s.requireKnown(ctx, q, userID); err != nil {
		return Counts{}, err
	}
	c, err := q.GetCounts(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Counts{}, nil
	}
	if err != nil {
		return Counts{}, fmt.Errorf("get counts: %w", err)
	}
	return Counts{Followers: c.FollowersCount, Following: c.FollowingCount}, nil
}

// Relationship 是 caller 與某使用者之間的關係。
type Relationship struct {
	UserID     int64
	Following  bool // caller 追蹤 UserID
	FollowedBy bool // UserID 追蹤 caller
	Blocking   bool // caller 封鎖 UserID
	BlockedBy  bool // UserID 封鎖 caller
	Muting     bool // caller 靜音 UserID
	// caller 已送出追蹤請求、UserID 還沒處理
	Requested bool
	// UserID 向 caller 送出了追蹤請求
	RequestedBy bool
	Protected   bool
}

func (s *Service) GetRelationships(ctx context.Context, caller int64, ids []int64) ([]Relationship, error) {
	if len(ids) > MaxRelationshipsReq {
		return nil, fmt.Errorf("%w: at most %d user ids", ErrInvalidArgument, MaxRelationshipsReq)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	q := store.New(s.pool)
	following, err := q.FollowingAmong(ctx, store.FollowingAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("following: %w", err)
	}
	followers, err := q.FollowersAmong(ctx, store.FollowersAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("followers: %w", err)
	}
	blocking, err := q.BlockingAmong(ctx, store.BlockingAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("blocking: %w", err)
	}
	blockedBy, err := q.BlockedByAmong(ctx, store.BlockedByAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("blocked by: %w", err)
	}
	muting, err := q.MutingAmong(ctx, store.MutingAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("muting: %w", err)
	}
	requested, err := q.RequestedAmong(ctx, store.RequestedAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("requested: %w", err)
	}
	requestedBy, err := q.RequestedByAmong(ctx, store.RequestedByAmongParams{UserID: caller, UserIds: ids})
	if err != nil {
		return nil, fmt.Errorf("requested by: %w", err)
	}
	protected, err := q.ProtectedAmong(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("protected: %w", err)
	}
	req, reqBy, prot := toSet(requested), toSet(requestedBy), toSet(protected)
	fing, fby := toSet(following), toSet(followers)
	bing, bby, ming := toSet(blocking), toSet(blockedBy), toSet(muting)
	seen := make(map[int64]bool, len(ids))
	out := make([]Relationship, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Relationship{
			UserID: id, Following: fing[id], FollowedBy: fby[id], Blocking: bing[id], BlockedBy: bby[id], Muting: ming[id],
			Requested: req[id], RequestedBy: reqBy[id], Protected: prot[id],
		})
	}
	return out, nil
}

// ListPopularFollowing 回傳 userID 追蹤的人當中，追蹤者數 >= minFollowers 的帳號。
func (s *Service) ListPopularFollowing(ctx context.Context, userID, minFollowers int64) ([]int64, error) {
	if minFollowers < 1 {
		return nil, fmt.Errorf("%w: min_followers_count must be >= 1", ErrInvalidArgument)
	}
	ids, err := store.New(s.pool).ListPopularFollowing(ctx, store.ListPopularFollowingParams{UserID: userID, MinFollowers: minFollowers})
	if err != nil {
		return nil, fmt.Errorf("list popular following: %w", err)
	}
	return ids, nil
}

// RegisterUser 記錄新使用者（事件處理，冪等）。
func (s *Service) RegisterUser(ctx context.Context, tx pgx.Tx, userID int64) error {
	return store.New(tx).AddKnownUser(ctx, userID)
}

// BuryUser 記錄使用者已刪除，之後他的追蹤／取消追蹤一律被拒、別人也不能追蹤他。
// 須在獨立交易中呼叫並 commit 後，再呼叫 DeleteUser（見 libs/tombstone）。
func (s *Service) BuryUser(ctx context.Context, userID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, userID) })
}

// DeleteUser 移除使用者的所有追蹤關係並修正對方的計數（事件處理，冪等）。
func (s *Service) DeleteUser(ctx context.Context, tx pgx.Tx, userID int64) error {
	q := store.New(tx)
	for _, step := range []func(context.Context, int64) error{
		q.DecrementFollowingOfFollowers,
		q.DecrementFollowersOfFollowees,
		q.DeleteFollowsOfUser,
		q.DeleteBlocksOfUser,
		q.DeleteMutesOfUser,
		q.DeleteSuggestionDismissalsOfUser,
		q.DeleteFollowRequestsOfUser,
		q.DeleteProtectedOfUser,
		q.DeleteSuspended,
		q.DeleteListsOfOwner,
		q.DeleteListMembershipsOfUser,
		q.DeleteUserCounts,
		q.DeleteKnownUser,
	} {
		if err := step(ctx, userID); err != nil {
			return fmt.Errorf("delete user %d: %w", userID, err)
		}
	}
	return nil
}

// SetSuspended 維護 auth 停權狀態的副本（事件處理，冪等）。
func (s *Service) SetSuspended(ctx context.Context, userID int64, suspended bool) error {
	q := store.New(s.pool)
	if suspended {
		return q.InsertSuspended(ctx, userID)
	}
	return q.DeleteSuspended(ctx, userID)
}

func (s *Service) requireKnown(ctx context.Context, q *store.Queries, userID int64) error {
	known, err := q.IsKnownUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("check user: %w", err)
	}
	if !known {
		return ErrNotFound
	}
	return nil
}

func toSet(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

const pageTokenPrefix = "g1:"

func encodePageToken(cursor int64) string { return pagetoken.Encode(pageTokenPrefix, cursor) }

func decodePageToken(tok string) (int64, error) {
	v, err := pagetoken.Decode(pageTokenPrefix, tok)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return v, nil
}
