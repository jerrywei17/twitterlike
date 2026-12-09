package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// SetMuted 更新 graph 靜音關係的副本（userID 靜音 mutedID）。有改變時通知 userID 的 WatchInbox（未讀數可能改變）。
// 任一方已刪除帳號時不動作（事件可能晚於 UserDeleted 到達）。冪等。
func (s *Service) SetMuted(ctx context.Context, userID, mutedID int64, muted bool) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID, mutedID); err != nil {
			return err
		}
		q := store.New(tx)
		p := store.MuteParams{UserID: userID, MutedID: mutedID}
		var n int64
		var err error
		if muted {
			n, err = q.Mute(ctx, p)
		} else {
			n, err = q.Unmute(ctx, store.UnmuteParams(p))
		}
		if err != nil {
			return fmt.Errorf("set muted: %w", err)
		}
		if n == 0 {
			return nil
		}
		return q.NotifyInbox(ctx, strconv.FormatInt(userID, 10))
	})
	if errors.Is(err, tombstone.ErrUserDeleted) {
		return nil
	}
	return err
}
