package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// ErrRequestTextOnly：對方尚未接受的訊息請求不能附加圖片。
var ErrRequestTextOnly = errors.New("message requests can only contain text until accepted")

// Settings 是私訊設定。
type Settings struct {
	AllowMessageRequests bool
}

// DefaultSettings：沒有設定過時接受訊息請求。
var DefaultSettings = Settings{AllowMessageRequests: true}

func (s *Service) allowsRequests(ctx context.Context, q *store.Queries, userID int64) (bool, error) {
	allow, err := q.GetSettings(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultSettings.AllowMessageRequests, nil
	}
	if err != nil {
		return false, fmt.Errorf("get settings: %w", err)
	}
	return allow, nil
}

// GetSettings 回傳 userID 的私訊設定。
func (s *Service) GetSettings(ctx context.Context, userID int64) (Settings, error) {
	allow, err := s.allowsRequests(ctx, store.New(s.pool), userID)
	return Settings{AllowMessageRequests: allow}, err
}

// UpdateSettings 更新 userID 的私訊設定。關閉訊息請求不影響已收到的請求。
func (s *Service) UpdateSettings(ctx context.Context, userID int64, st Settings) (Settings, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		return store.New(tx).UpsertSettings(ctx, store.UpsertSettingsParams{UserID: userID, AllowMessageRequests: st.AllowMessageRequests})
	})
	if err != nil {
		return Settings{}, err
	}
	return st, nil
}

// AcceptRequest 接受 peer 傳給 userID 的訊息請求：對話移到收件匣。不是請求時不動作。
func (s *Service) AcceptRequest(ctx context.Context, userID, peer int64) error {
	if userID == peer || peer <= 0 {
		return fmt.Errorf("%w: invalid peer_user_id", ErrInvalidArgument)
	}
	if _, err := store.New(s.pool).AcceptRequest(ctx, store.AcceptRequestParams{UserID: userID, PeerID: peer}); err != nil {
		return fmt.Errorf("accept request: %w", err)
	}
	return nil
}

// Requests 回傳別人傳給 userID、還沒接受的訊息請求數（上限 MaxUnread）。
func (s *Service) Requests(ctx context.Context, userID int64) (int64, error) {
	return store.New(s.pool).CountRequests(ctx, store.CountRequestsParams{UserID: userID, MaxCount: MaxUnread})
}
