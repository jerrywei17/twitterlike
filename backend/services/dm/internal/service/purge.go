package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

const purgeBatchSize = 1000

// SetSuspended 維護 auth 停權狀態的副本（事件處理，冪等）。他所在群組的其他成員重新取得（他的訊息隱藏或恢復）。
func (s *Service) SetSuspended(ctx context.Context, userID int64, suspended bool) error {
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		var n int64
		var err error
		if suspended {
			n, err = q.InsertSuspended(ctx, userID)
		} else {
			n, err = q.DeleteSuspended(ctx, userID)
		}
		if err != nil || n == 0 {
			return err
		}
		return q.TouchCoMembers(ctx, userID)
	})
}

// DeleteUser 帳號刪除：寫入墓碑（之後寄給他或由他寄出都被拒）後，分批刪除他參與的所有一對一對話（雙方都看不到），
// 把他移出所有群組（不產生系統訊息；最後一位成員時刪除群組）並刪除他在群組中傳的訊息。冪等。
func (s *Service) DeleteUser(ctx context.Context, userID int64) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, userID) }); err != nil {
		return err
	}
	if err := s.purgeGroups(ctx, userID); err != nil {
		return err
	}
	q := store.New(s.pool)
	if err := q.DeleteParticipantsOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete participants: %w", err)
	}
	if _, err := q.DeleteSuspended(ctx, userID); err != nil {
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

// purgeGroups 把 userID 移出所有群組，再分批刪除他在群組中傳的一般訊息（含已離開的群組），讓涉及的群組成員重新取得。
func (s *Service) purgeGroups(ctx context.Context, userID int64) error {
	q := store.New(s.pool)
	groups, err := q.ListGroupsOfUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("list groups: %w", err)
	}
	for _, groupID := range groups {
		err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			if _, err := lockMember(ctx, q, groupID, userID); err != nil {
				return err
			}
			if _, err := q.DeleteGroupMember(ctx, store.DeleteGroupMemberParams{GroupID: groupID, UserID: userID}); err != nil {
				return fmt.Errorf("delete member: %w", err)
			}
			if err := q.TouchGroupMembers(ctx, groupID); err != nil {
				return fmt.Errorf("touch members: %w", err)
			}
			return s.afterLeave(ctx, tx, groupID, userID, nil, s.nowUTC())
		})
		if err != nil && !errors.Is(err, ErrGroupNotFound) {
			return fmt.Errorf("leave group %d: %w", groupID, err)
		}
	}
	touched := map[int64]bool{}
	for {
		ids, err := q.DeleteGroupMessagesOfUser(ctx, store.DeleteGroupMessagesOfUserParams{UserID: userID, MaxRows: purgeBatchSize})
		if err != nil {
			return fmt.Errorf("delete group messages: %w", err)
		}
		for _, g := range ids {
			if !touched[g] {
				touched[g] = true
				if err := q.TouchGroupMembers(ctx, g); err != nil {
					return fmt.Errorf("touch members: %w", err)
				}
			}
		}
		if len(ids) < purgeBatchSize {
			break
		}
	}
	if err := q.DeleteGroupHiddenOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete hidden: %w", err)
	}
	if err := q.DeleteGroupTypingOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete typing: %w", err)
	}
	return nil
}
