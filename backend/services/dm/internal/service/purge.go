package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/twitterlike/backend/libs/tombstone"
	"github.com/twitterlike/backend/services/dm/internal/store"
)

const purgeBatchSize = 1000

// SetSuspended 維護 auth 停權狀態的副本（事件處理，冪等）。
func (s *Service) SetSuspended(ctx context.Context, userID int64, suspended bool) error {
	q := store.New(s.pool)
	if suspended {
		return q.InsertSuspended(ctx, userID)
	}
	return q.DeleteSuspended(ctx, userID)
}

// DeleteUser 帳號刪除：寫入墓碑（之後寄給他或由他寄出都被拒）後，分批刪除他參與的所有對話（雙方都看不到）。冪等。
func (s *Service) DeleteUser(ctx context.Context, userID int64) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, userID) }); err != nil {
		return err
	}
	q := store.New(s.pool)
	if err := q.DeleteParticipantsOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete participants: %w", err)
	}
	if err := q.DeleteSuspended(ctx, userID); err != nil {
		return fmt.Errorf("delete suspended: %w", err)
	}
	if err := q.DeleteInboxChanges(ctx, userID); err != nil {
		return fmt.Errorf("delete inbox changes: %w", err)
	}
	if err := q.DeleteMutedOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete muted: %w", err)
	}
	if err := q.DeleteSettings(ctx, userID); err != nil {
		return fmt.Errorf("delete settings: %w", err)
	}
	if err := q.DeleteTypingOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete typing: %w", err)
	}
	for {
		n, err := q.DeleteMessagesOfUser(ctx, store.DeleteMessagesOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
		if err != nil {
			return fmt.Errorf("delete messages: %w", err)
		}
		if n < purgeBatchSize {
			return nil
		}
	}
}
