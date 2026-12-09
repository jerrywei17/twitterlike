package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/store"
)

// IsProtected 回傳 userID 是否為受保護的帳號。
func (s *Service) IsProtected(ctx context.Context, userID int64) (bool, error) {
	return store.New(s.pool).IsProtected(ctx, userID)
}

// UpdatePrivacy 設定 userID 是否為受保護的帳號；有改變時發出 UserProtectionChanged。
// 改為公開時核准所有尚未處理的追蹤請求（追蹤數已達上限的請求者略過），請求全部移除。
func (s *Service) UpdatePrivacy(ctx context.Context, userID int64, protected bool) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		var n int64
		var err error
		if protected {
			n, err = q.InsertProtected(ctx, userID)
		} else {
			// 刪除標記取得排他鎖：進行中的 Follow（FOR SHARE）完成後才繼續，之後的請求都看得到。
			n, err = q.DeleteProtected(ctx, userID)
		}
		if err != nil {
			return fmt.Errorf("update protected: %w", err)
		}
		if n == 0 {
			return nil
		}
		if !protected {
			if err := s.acceptAll(ctx, tx, userID, now); err != nil {
				return err
			}
		}
		return s.enqueue(ctx, tx, userID, func(eventID int64) proto.Message {
			return &eventsv1.UserProtectionChanged{EventId: eventID, UserId: userID, Protected: protected, CreateTime: timestamppb.New(now)}
		})
	})
}

func (s *Service) acceptAll(ctx context.Context, tx pgx.Tx, target int64, now time.Time) error {
	q := store.New(tx)
	requesters, err := q.AllFollowRequestsTo(ctx, target)
	if err != nil {
		return fmt.Errorf("list follow requests: %w", err)
	}
	for _, r := range requesters {
		if err := q.LockPair(ctx, store.LockPairParams{A: r, B: target}); err != nil {
			return err
		}
		if c, err := q.GetCounts(ctx, r); err == nil && c.FollowingCount >= MaxFollowing {
			// 無法核准：請求在下面一併刪除
			if err := s.enqueueRequestRemoved(ctx, tx, r, target, now); err != nil {
				return err
			}
			continue
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get counts: %w", err)
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if err := s.follow(ctx, tx, r, target, id, now, true); err != nil {
			return err
		}
	}
	if err := q.DeleteFollowRequestsTo(ctx, target); err != nil {
		return fmt.Errorf("delete follow requests: %w", err)
	}
	return nil
}

// AcceptFollowRequest 核准 requester 對 target 的追蹤請求。沒有這個請求：ErrNotFound；
// 請求者的追蹤數已達上限：ErrFollowLimit（請求一併移除）。
func (s *Service) AcceptFollowRequest(ctx context.Context, target, requester int64) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, target, requester); err != nil {
			if errors.Is(err, tombstone.ErrUserDeleted) {
				return ErrNotFound
			}
			return err
		}
		q := store.New(tx)
		if err := q.LockPair(ctx, store.LockPairParams{A: requester, B: target}); err != nil {
			return err
		}
		n, err := q.DeleteFollowRequest(ctx, store.DeleteFollowRequestParams{RequesterID: requester, TargetID: target})
		if err != nil {
			return fmt.Errorf("delete follow request: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		return s.follow(ctx, tx, requester, target, id, now, true)
	})
	if errors.Is(err, ErrFollowLimit) {
		// 交易已回滾：另外移除請求
		if derr := s.DeclineFollowRequest(ctx, target, requester); derr != nil {
			return derr
		}
	}
	return err
}

// DeclineFollowRequest 拒絕 requester 的追蹤請求；沒有時不動作。
func (s *Service) DeclineFollowRequest(ctx context.Context, target, requester int64) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.removeFollowRequest(ctx, tx, requester, target, now)
	})
}

// removeFollowRequest 刪除 requester 對 target 的追蹤請求，有刪除時發出 FollowRequestRemoved。
func (s *Service) removeFollowRequest(ctx context.Context, tx pgx.Tx, requester, target int64, now time.Time) error {
	n, err := store.New(tx).DeleteFollowRequest(ctx, store.DeleteFollowRequestParams{RequesterID: requester, TargetID: target})
	if err != nil {
		return fmt.Errorf("delete follow request: %w", err)
	}
	if n == 0 {
		return nil
	}
	return s.enqueueRequestRemoved(ctx, tx, requester, target, now)
}

// enqueueRequestRemoved：key 是請求者，與 FollowRequested、核准時的 UserFollowed 保序。
func (s *Service) enqueueRequestRemoved(ctx context.Context, tx pgx.Tx, requester, target int64, now time.Time) error {
	return s.enqueue(ctx, tx, requester, func(eventID int64) proto.Message {
		return &eventsv1.FollowRequestRemoved{EventId: eventID, RequesterId: requester, TargetId: target, CreateTime: timestamppb.New(now)}
	})
}

// ListFollowRequests 列出別人送給 userID 的追蹤請求，最新的在前。
func (s *Service) ListFollowRequests(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	return s.list(ctx, userID, false, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListFollowRequests(ctx, store.ListFollowRequestsParams{UserID: userID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}

// Internal 作為 viewer 傳入清單函式：內部服務呼叫，不檢查受保護的帳號。
const Internal int64 = -1

// checkVisible：userID 受保護時，只有本人與追蹤者可以查看（viewer 為 0 表示未登入，Internal 表示內部服務）。
func (s *Service) checkVisible(ctx context.Context, viewer, userID int64) error {
	if viewer == userID || viewer == Internal {
		return nil
	}
	q := store.New(s.pool)
	protected, err := q.IsProtected(ctx, userID)
	if err != nil {
		return fmt.Errorf("check protected: %w", err)
	}
	if !protected {
		return nil
	}
	if viewer != 0 {
		following, err := q.IsFollowing(ctx, store.IsFollowingParams{FollowerID: viewer, FolloweeID: userID})
		if err != nil {
			return fmt.Errorf("check following: %w", err)
		}
		if following {
			return nil
		}
	}
	return ErrProtected
}
