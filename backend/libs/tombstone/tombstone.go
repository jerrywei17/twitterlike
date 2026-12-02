// Package tombstone 記錄已刪除的使用者，讓服務在處理 UserDeleted 之後拒絕該使用者的後續寫入。
//
// 帳號刪除後，尚未過期的 access token（最多 15 分鐘）仍能通過 gateway。為了不留下刪除後才寫入的資料：
//
//   - 寫入交易一開始呼叫 Guard：對使用者取共享鎖，並確認沒有墓碑。
//   - 處理 UserDeleted 時，先在獨立交易中呼叫 Bury（取排他鎖、寫入墓碑）並 commit，再刪除該使用者的資料。
//
// Bury 會等進行中的寫入交易結束；之後的寫入會看到墓碑而失敗。因此刪除資料時，
// 所有可能存在的寫入都已 commit，不會漏刪。
//
// 使用的服務須在自己的 migration 建立資料表：
//
//	CREATE TABLE deleted_users (user_id BIGINT PRIMARY KEY, deleted_at TIMESTAMPTZ NOT NULL DEFAULT now());
package tombstone

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

var ErrUserDeleted = errors.New("user has been deleted")

// lockKey 以 namespace 雜湊出 advisory lock 的 key，避免與其他用途（如 outbox relay）的 key 相撞。
const lockKey = `hashtextextended('tombstone:' || $1::bigint::text, 0)`

// Guard 在寫入交易中確認這些使用者都沒有被刪除；有任何一位已刪除時回傳 ErrUserDeleted。
// 共享鎖持有到交易結束。
func Guard(ctx context.Context, tx pgx.Tx, userIDs ...int64) error {
	ids := slices.Clone(userIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+lockKey+`)`, id); err != nil {
			return fmt.Errorf("tombstone lock: %w", err)
		}
	}
	var deleted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deleted_users WHERE user_id = ANY($1))`, ids).Scan(&deleted); err != nil {
		return fmt.Errorf("tombstone check: %w", err)
	}
	if deleted {
		return ErrUserDeleted
	}
	return nil
}

// Bury 記錄使用者已刪除（冪等）。須在獨立交易中呼叫並 commit 後，才開始刪除該使用者的資料。
func Bury(ctx context.Context, tx pgx.Tx, userID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+lockKey+`)`, userID); err != nil {
		return fmt.Errorf("tombstone lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO deleted_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID); err != nil {
		return fmt.Errorf("tombstone insert: %w", err)
	}
	return nil
}

// IsDeleted 回傳使用者是否已刪除（不取鎖；只用於讀取路徑）。
func IsDeleted(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, userID int64) (bool, error) {
	var deleted bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deleted_users WHERE user_id = $1)`, userID).Scan(&deleted)
	return deleted, err
}
