package service

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// InboxChannel 是收件匣可能改變時的 Postgres NOTIFY channel（participants 的 trigger），payload 為使用者 ID。
const InboxChannel = "dm_inbox"

func NewListener(pool *pgxpool.Pool) *live.PGListener { return live.NewPGListener(pool, InboxChannel) }

// InboxState 是 WatchInbox 送出的狀態。
type InboxState struct {
	UnreadConversations int64
	LatestMessageID     int64
	ReadVersion         int64
	ChangeVersion       int64
	Requests            int64
	typing              string // 見 Typing()
}

// WatchInbox 先送出目前的收件匣狀態，之後改變時再送。
func (s *Service) WatchInbox(ctx context.Context, l *live.PGListener, cfg live.WatchConfig, userID int64, send func(InboxState) error) error {
	sig, cancel := l.Subscribe(userID)
	defer cancel()
	return live.Watch(ctx, cfg, sig, func(ctx context.Context) (InboxState, error) {
		q := store.New(s.pool)
		n, err := s.UnreadConversations(ctx, userID)
		if err != nil {
			return InboxState{}, err
		}
		st, err := q.InboxState(ctx, userID)
		if err != nil {
			return InboxState{}, err
		}
		gst, err := q.GroupInboxState(ctx, userID)
		if err != nil {
			return InboxState{}, err
		}
		st.LatestMessageID = max(st.LatestMessageID, gst.LatestMessageID)
		st.ReadVersion = max(st.ReadVersion, gst.ReadVersion)
		st.ChangeVersion = max(st.ChangeVersion, gst.ChangeVersion)
		reqs, err := s.Requests(ctx, userID)
		if err != nil {
			return InboxState{}, err
		}
		typing, err := q.ListTyping(ctx, store.ListTypingParams{PeerID: userID, Now: s.now().UTC()})
		if err != nil {
			return InboxState{}, err
		}
		groupTyping, err := q.ListGroupTyping(ctx, store.ListGroupTypingParams{ViewerID: userID, Now: s.now().UTC()})
		if err != nil {
			return InboxState{}, err
		}
		return InboxState{
			UnreadConversations: n, LatestMessageID: st.LatestMessageID, ReadVersion: st.ReadVersion, ChangeVersion: st.ChangeVersion,
			Requests: reqs, typing: typingKey(typing, groupTyping),
		}, nil
	}, send)
}
