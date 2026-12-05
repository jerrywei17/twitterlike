package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	dmv1 "github.com/twitterlike/backend/gen/twitterlike/dm/v1"
	"github.com/twitterlike/backend/services/dm/internal/store"
)

// TypingTTL 是一次 SetTyping 有效的時間；客戶端持續輸入時每隔 TypingRefresh 再呼叫。
const (
	TypingTTL     = 7 * time.Second
	TypingRefresh = 4 * time.Second
)

// Typing 是「userID 正在輸入，到 Expires 為止」。
type Typing struct {
	UserID  int64
	Expires time.Time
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

// typingKey 把正在輸入的人編碼成可比較的字串（WatchInbox 的狀態必須是 comparable）。
func typingKey(rows []store.ListTypingRow) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strconv.FormatInt(r.UserID, 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(r.ExpiresAt.UnixMicro(), 10))
		b.WriteByte(',')
	}
	return b.String()
}

// Typing 解碼 InboxState 中正在輸入的人。
func (st InboxState) Typing() []Typing {
	var out []Typing
	for _, item := range strings.Split(strings.TrimSuffix(st.typing, ","), ",") {
		uid, exp, ok := strings.Cut(item, ":")
		if !ok {
			continue
		}
		u, err1 := strconv.ParseInt(uid, 10, 64)
		e, err2 := strconv.ParseInt(exp, 10, 64)
		if err1 == nil && err2 == nil {
			out = append(out, Typing{UserID: u, Expires: time.UnixMicro(e).UTC()})
		}
	}
	return out
}
