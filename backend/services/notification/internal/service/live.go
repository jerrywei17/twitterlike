package service

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jerrywei17/twitterlike/backend/libs/live"
)

// UnreadChannel 是未讀數可能改變時的 Postgres NOTIFY channel（見 migrations/00003），payload 為使用者 ID。
const UnreadChannel = "notification_unread"

func NewListener(pool *pgxpool.Pool) *live.PGListener { return live.NewPGListener(pool, UnreadChannel) }

// WatchUnread 先送出目前的未讀數，之後數量改變時再送；cfg.MaxDuration 到期或 ctx 結束時回傳 nil。
func (s *Service) WatchUnread(ctx context.Context, l *live.PGListener, cfg live.WatchConfig, userID int64, send func(int64) error) error {
	sig, cancel := l.Subscribe(userID)
	defer cancel()
	return live.Watch(ctx, cfg, sig, func(ctx context.Context) (int64, error) { return s.UnreadCount(ctx, userID) }, send)
}
