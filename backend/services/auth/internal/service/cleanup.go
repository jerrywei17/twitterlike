package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/outbox"
	"github.com/twitterlike/backend/services/auth/internal/store"
)

const cleanupBatchSize = 100

// DeleteExpiredUnverified 刪除註冊超過 ttl 仍未驗證 email 的帳號，並發出 UserDeleted 事件。
// 可在多個副本同時執行（SKIP LOCKED）。回傳刪除數量。
func (s *Service) DeleteExpiredUnverified(ctx context.Context, ttl time.Duration) (int, error) {
	before := s.now().UTC().Add(-ttl)
	total := 0
	for {
		n, err := s.deleteUnverifiedBatch(ctx, before)
		total += n
		if err != nil || n < cleanupBatchSize {
			return total, err
		}
	}
}

func (s *Service) deleteUnverifiedBatch(ctx context.Context, before time.Time) (int, error) {
	var deleted int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		ids, err := q.LockExpiredUnverifiedUsers(ctx, store.LockExpiredUnverifiedUsersParams{
			Before: before, MaxRows: cleanupBatchSize,
		})
		if err != nil {
			return fmt.Errorf("select expired: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		for _, del := range []func(context.Context, []int64) error{
			q.DeleteRefreshTokensForUsers,
			q.DeleteEmailVerificationsForUsers,
			q.DeletePasswordResetsForUsers,
			q.DeleteIdentitiesForUsers,
			q.DeleteCredentials,
		} {
			if err := del(ctx, ids); err != nil {
				return fmt.Errorf("delete: %w", err)
			}
		}
		now := timestamppb.New(s.now())
		for _, id := range ids {
			eventID, err := s.ids.Next()
			if err != nil {
				return err
			}
			if err := outbox.Enqueue(ctx, tx, outbox.Message{
				ID:    eventID,
				Topic: TopicAuthEvents,
				Key:   []byte(strconv.FormatInt(id, 10)),
				Event: &eventsv1.UserDeleted{
					EventId:    eventID,
					UserId:     id,
					DeleteTime: now,
					Reason:     eventsv1.UserDeletedReason_USER_DELETED_REASON_UNVERIFIED_EXPIRED,
				},
			}); err != nil {
				return err
			}
		}
		deleted = len(ids)
		return nil
	})
	return deleted, err
}

// DeleteExpiredPasswordResets 刪除過期的重設 token。
func (s *Service) DeleteExpiredPasswordResets(ctx context.Context) (int64, error) {
	return store.New(s.pool).DeleteExpiredPasswordResets(ctx, s.now().UTC())
}
