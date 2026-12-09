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

// Block 封鎖 target：解除雙方的追蹤關係（各自發出 UserUnfollowed），並發出 UserBlocked。已封鎖時不動作。
func (s *Service) Block(ctx context.Context, blocker, target int64) error {
	if blocker == target {
		return fmt.Errorf("%w: cannot block yourself", ErrInvalidArgument)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q, err := s.beginRelation(ctx, tx, blocker, target)
		if err != nil {
			return err
		}
		// 與 Follow 互斥：不會在封鎖後留下並行建立的追蹤。
		if err := q.LockPair(ctx, store.LockPairParams{A: blocker, B: target}); err != nil {
			return err
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		n, err := q.InsertBlock(ctx, store.InsertBlockParams{BlockerID: blocker, BlockedID: target, ID: id, CreatedAt: now})
		if err != nil {
			return fmt.Errorf("insert block: %w", err)
		}
		if n == 0 {
			return nil
		}
		if c, err := q.CountBlocks(ctx, blocker); err != nil {
			return fmt.Errorf("count blocks: %w", err)
		} else if c > MaxBlocks {
			return ErrBlockLimit
		}
		if err := q.DeleteListMembershipsBetween(ctx, store.DeleteListMembershipsBetweenParams{A: blocker, B: target}); err != nil {
			return fmt.Errorf("delete list memberships: %w", err)
		}
		if err := q.DeleteFollowRequestsBetween(ctx, store.DeleteFollowRequestsBetweenParams{A: blocker, B: target}); err != nil {
			return fmt.Errorf("delete follow requests: %w", err)
		}
		// 依 user_id 順序解除，與 adjustCounts 的鎖順序一致。
		pairs := [][2]int64{{blocker, target}, {target, blocker}}
		if target < blocker {
			pairs[0], pairs[1] = pairs[1], pairs[0]
		}
		for _, p := range pairs {
			if err := s.unfollow(ctx, tx, p[0], p[1], now); err != nil {
				return err
			}
		}
		return s.enqueue(ctx, tx, blocker, func(eventID int64) proto.Message {
			return &eventsv1.UserBlocked{EventId: eventID, BlockerId: blocker, BlockedId: target, CreateTime: timestamppb.New(now)}
		})
	})
}

// Unblock 解除封鎖（不恢復追蹤）。未封鎖時不動作。
func (s *Service) Unblock(ctx context.Context, blocker, target int64) error {
	now := s.now().UTC()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, blocker); err != nil {
			return err
		}
		n, err := store.New(tx).DeleteBlock(ctx, store.DeleteBlockParams{BlockerID: blocker, BlockedID: target})
		if err != nil || n == 0 {
			return err
		}
		return s.enqueue(ctx, tx, blocker, func(eventID int64) proto.Message {
			return &eventsv1.UserUnblocked{EventId: eventID, BlockerId: blocker, BlockedId: target, CreateTime: timestamppb.New(now)}
		})
	})
}

// Mute 靜音 target（不影響追蹤）。已靜音時不動作。
func (s *Service) Mute(ctx context.Context, muter, target int64) error {
	if muter == target {
		return fmt.Errorf("%w: cannot mute yourself", ErrInvalidArgument)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q, err := s.beginRelation(ctx, tx, muter, target)
		if err != nil {
			return err
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		n, err := q.InsertMute(ctx, store.InsertMuteParams{MuterID: muter, MutedID: target, ID: id, CreatedAt: now})
		if err != nil {
			return fmt.Errorf("insert mute: %w", err)
		}
		if n == 0 {
			return nil
		}
		if c, err := q.CountMutes(ctx, muter); err != nil {
			return fmt.Errorf("count mutes: %w", err)
		} else if c > MaxMutes {
			return ErrMuteLimit
		}
		return s.enqueue(ctx, tx, muter, func(eventID int64) proto.Message {
			return &eventsv1.UserMuted{EventId: eventID, MuterId: muter, MutedId: target, CreateTime: timestamppb.New(now)}
		})
	})
}

// Unmute 解除靜音。未靜音時不動作。
func (s *Service) Unmute(ctx context.Context, muter, target int64) error {
	now := s.now().UTC()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, muter); err != nil {
			return err
		}
		n, err := store.New(tx).DeleteMute(ctx, store.DeleteMuteParams{MuterID: muter, MutedID: target})
		if err != nil || n == 0 {
			return err
		}
		return s.enqueue(ctx, tx, muter, func(eventID int64) proto.Message {
			return &eventsv1.UserUnmuted{EventId: eventID, MuterId: muter, MutedId: target, CreateTime: timestamppb.New(now)}
		})
	})
}

// beginRelation 檢查行為者未刪除、對象存在（已刪除視為不存在）。
func (s *Service) beginRelation(ctx context.Context, tx pgx.Tx, actor, target int64) (*store.Queries, error) {
	if err := tombstone.Guard(ctx, tx, actor); err != nil {
		return nil, err
	}
	if err := tombstone.Guard(ctx, tx, target); errors.Is(err, tombstone.ErrUserDeleted) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	q := store.New(tx)
	if err := s.requireKnown(ctx, q, target); err != nil {
		return nil, err
	}
	return q, nil
}

func (s *Service) ListBlocked(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	return s.list(ctx, userID, false, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListBlocked(ctx, store.ListBlockedParams{UserID: userID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}

func (s *Service) ListMuted(ctx context.Context, userID int64, pageSize int32, pageToken string) (Page, error) {
	return s.list(ctx, userID, false, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListMuted(ctx, store.ListMutedParams{UserID: userID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}

// FilterHidden 回傳 ids 中 userID 不應在動態中看到的人：userID 封鎖或靜音的人，以及封鎖 userID 的人。
func (s *Service) FilterHidden(ctx context.Context, userID int64, ids []int64) ([]int64, error) {
	if len(ids) > MaxFilterHidden {
		return nil, fmt.Errorf("%w: at most %d user ids", ErrInvalidArgument, MaxFilterHidden)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	q := store.New(s.pool)
	hidden := map[int64]bool{}
	for _, fetch := range []func() ([]int64, error){
		func() ([]int64, error) {
			return q.BlockingAmong(ctx, store.BlockingAmongParams{UserID: userID, UserIds: ids})
		},
		func() ([]int64, error) {
			return q.BlockedByAmong(ctx, store.BlockedByAmongParams{UserID: userID, UserIds: ids})
		},
		func() ([]int64, error) {
			return q.MutingAmong(ctx, store.MutingAmongParams{UserID: userID, UserIds: ids})
		},
	} {
		got, err := fetch()
		if err != nil {
			return nil, fmt.Errorf("filter hidden: %w", err)
		}
		for _, id := range got {
			hidden[id] = true
		}
	}
	out := make([]int64, 0, len(hidden))
	for id := range hidden {
		out = append(out, id)
	}
	return out, nil
}
