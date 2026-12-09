package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// TypingTTL 是一次 SetTyping 有效的時間；客戶端持續輸入時每隔 TypingRefresh 再呼叫。
const (
	TypingTTL     = 7 * time.Second
	TypingRefresh = 4 * time.Second
)

// Typing 是「userID 正在輸入，到 Expires 為止」；GroupID 非 0 時是在群組中輸入。
type Typing struct {
	UserID  int64
	Expires time.Time
	GroupID int64
}

// SetTyping 設定或清除 userID 對 peer 的「正在輸入」。peer 看不到時（不能直接傳給他）不動作。
func (s *Service) SetTyping(ctx context.Context, userID, peer int64, typing bool) error {
	if userID == peer || peer <= 0 {
		return fmt.Errorf("%w: invalid peer_user_id", ErrInvalidArgument)
	}
	q := store.New(s.pool)
	if !typing {
		return q.DeleteTyping(ctx, store.DeleteTypingParams{UserID: userID, PeerID: peer})
	}
	reason, asRequest, err := s.denied(ctx, q, userID, peer)
	if err != nil {
		return err
	}
	if reason != dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED || asRequest {
		return nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	if err := q.DeleteExpiredTypingBy(ctx, store.DeleteExpiredTypingByParams{UserID: userID, Now: now}); err != nil {
		return fmt.Errorf("delete expired typing: %w", err)
	}
	return q.UpsertTyping(ctx, store.UpsertTypingParams{UserID: userID, PeerID: peer, ExpiresAt: now.Add(TypingTTL)})
}

// SetGroupTyping 設定或清除成員 userID 在群組中的「正在輸入」，並通知其他成員。不是成員時 ErrGroupNotFound。
func (s *Service) SetGroupTyping(ctx context.Context, userID, groupID int64, typing bool) error {
	if groupID <= 0 {
		return fmt.Errorf("%w: invalid group_id", ErrInvalidArgument)
	}
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: userID}); errors.Is(err, pgx.ErrNoRows) {
			return ErrGroupNotFound
		} else if err != nil {
			return fmt.Errorf("get member: %w", err)
		}
		if !typing {
			n, err := q.DeleteGroupTyping(ctx, store.DeleteGroupTypingParams{GroupID: groupID, UserID: userID})
			if err != nil || n == 0 {
				return err
			}
			return q.NotifyGroupMembers(ctx, groupID)
		}
		now := s.nowUTC()
		if err := q.DeleteExpiredGroupTypingBy(ctx, store.DeleteExpiredGroupTypingByParams{UserID: userID, Now: now}); err != nil {
			return fmt.Errorf("delete expired typing: %w", err)
		}
		if err := q.UpsertGroupTyping(ctx, store.UpsertGroupTypingParams{GroupID: groupID, UserID: userID, ExpiresAt: now.Add(TypingTTL)}); err != nil {
			return fmt.Errorf("upsert typing: %w", err)
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}

// typingKey 把正在輸入的人編碼成可比較的字串（WatchInbox 的狀態必須是 comparable）：每項為 group:user:expires。
func typingKey(direct []store.ListTypingRow, groups []store.GroupTyping) string {
	var b strings.Builder
	write := func(group, user int64, exp time.Time) {
		b.WriteString(strconv.FormatInt(group, 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(user, 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(exp.UnixMicro(), 10))
		b.WriteByte(',')
	}
	for _, r := range direct {
		write(0, r.UserID, r.ExpiresAt)
	}
	for _, r := range groups {
		write(r.GroupID, r.UserID, r.ExpiresAt)
	}
	return b.String()
}

// Typing 解碼 InboxState 中正在輸入的人。
func (st InboxState) Typing() []Typing {
	var out []Typing
	for _, item := range strings.Split(strings.TrimSuffix(st.typing, ","), ",") {
		parts := strings.Split(item, ":")
		if len(parts) != 3 {
			continue
		}
		g, err1 := strconv.ParseInt(parts[0], 10, 64)
		u, err2 := strconv.ParseInt(parts[1], 10, 64)
		e, err3 := strconv.ParseInt(parts[2], 10, 64)
		if err1 == nil && err2 == nil && err3 == nil {
			out = append(out, Typing{GroupID: g, UserID: u, Expires: time.UnixMicro(e).UTC()})
		}
	}
	return out
}
