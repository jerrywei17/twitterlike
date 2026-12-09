package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// UnsendWindow 是傳送後可以收回的時間。
const UnsendWindow = 24 * time.Hour

var (
	// ErrMessageNotFound：不是與 peer 的對話中的訊息。
	ErrMessageNotFound = errors.New("message not found")
	// ErrNotSender：只能收回自己傳送的訊息。
	ErrNotSender = errors.New("not the sender of this message")
	// ErrUnsendWindowClosed：超過 UnsendWindow。
	ErrUnsendWindowClosed = errors.New("message can no longer be unsent")
)

// UnsendableUntil 回傳 viewer 可收回 m 的期限；不是自己傳送的、已收回的回傳零值（期限已過也照樣回傳，由呼叫者比較）。
func UnsendableUntil(m Message, viewer int64) time.Time {
	if m.SenderID != viewer || !m.UnsentAt.IsZero() || m.Event != nil {
		return time.Time{}
	}
	return m.CreatedAt.Add(UnsendWindow)
}

// Unsend 由 userID 收回與 peer 對話中自己傳送的訊息（對雙方）：清除文字、刪除圖片（DirectMessageUnsent 讓 media 刪除檔案），
// 並通知兩位參與者的收件匣。已收回時直接回傳。
func (s *Service) Unsend(ctx context.Context, userID, peer, messageID int64) (Message, error) {
	if userID == peer || peer <= 0 || messageID <= 0 {
		return Message{}, fmt.Errorf("%w: invalid peer_user_id or message_id", ErrInvalidArgument)
	}
	low, high := pair(userID, peer)
	eventID, err := s.ids.Next()
	if err != nil {
		return Message{}, err
	}
	var out store.Message
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		m, err := q.GetMessage(ctx, store.GetMessageParams{UserLow: low, UserHigh: high, ID: messageID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMessageNotFound
		}
		if err != nil {
			return fmt.Errorf("get message: %w", err)
		}
		if m.SenderID != userID {
			return ErrNotSender
		}
		if m.UnsentAt.Valid {
			out = m
			return nil
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		if now.After(m.CreatedAt.Add(UnsendWindow)) {
			return ErrUnsendWindowClosed
		}
		if out, err = q.UnsendMessage(ctx, store.UnsendMessageParams{
			UserLow: low, UserHigh: high, ID: messageID, UnsentAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return fmt.Errorf("unsend: %w", err)
		}
		mediaIDs, err := q.DeleteMediaOfMessage(ctx, messageID)
		if err != nil {
			return fmt.Errorf("delete media: %w", err)
		}
		for _, u := range []int64{low, high} { // 固定順序，與傳送相同
			p := high
			if u == high {
				p = low
			}
			if err := q.TouchParticipant(ctx, store.TouchParticipantParams{UserID: u, PeerID: p}); err != nil {
				return fmt.Errorf("touch participant: %w", err)
			}
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicDMEvents, Key: []byte(strconv.FormatInt(userID, 10)),
			Event: &eventsv1.DirectMessageUnsent{
				EventId: eventID, MessageId: messageID, SenderId: userID, RecipientId: peer,
				MediaIds: mediaIDs, CreateTime: timestamppb.New(now),
			},
		})
	})
	if err != nil {
		return Message{}, err
	}
	return fromRow(out), nil
}

// DeleteMessage 讓 userID 不再看到與 peer 對話中的一則訊息（只對自己）。
func (s *Service) DeleteMessage(ctx context.Context, userID, peer, messageID int64) error {
	if userID == peer || peer <= 0 || messageID <= 0 {
		return fmt.Errorf("%w: invalid peer_user_id or message_id", ErrInvalidArgument)
	}
	low, high := pair(userID, peer)
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.GetMessage(ctx, store.GetMessageParams{UserLow: low, UserHigh: high, ID: messageID}); errors.Is(err, pgx.ErrNoRows) {
			return ErrMessageNotFound
		} else if err != nil {
			return fmt.Errorf("get message: %w", err)
		}
		n, err := q.HideMessage(ctx, store.HideMessageParams{UserID: userID, UserLow: low, UserHigh: high, MessageID: messageID})
		if err != nil {
			return fmt.Errorf("hide message: %w", err)
		}
		if n == 0 {
			return nil
		}
		return q.TouchParticipant(ctx, store.TouchParticipantParams{UserID: userID, PeerID: peer})
	})
}

// DeleteConversation 讓 userID 不再看到與 peer 目前的所有訊息（只對自己），對話在有新訊息前不出現在列表；也標示為已讀。
func (s *Service) DeleteConversation(ctx context.Context, userID, peer int64) error {
	if userID == peer || peer <= 0 {
		return fmt.Errorf("%w: invalid peer_user_id", ErrInvalidArgument)
	}
	if _, err := store.New(s.pool).ClearConversation(ctx, store.ClearConversationParams{UserID: userID, PeerID: peer}); err != nil {
		return fmt.Errorf("clear conversation: %w", err)
	}
	return nil
}

// GetMessage 回傳 userID 與 peer 的對話中，userID 看得到的一則訊息（含圖片）。
func (s *Service) GetMessage(ctx context.Context, userID, peer, messageID int64) (Message, error) {
	if userID == peer || peer <= 0 || messageID <= 0 {
		return Message{}, fmt.Errorf("%w: invalid peer_user_id or message_id", ErrInvalidArgument)
	}
	low, high := pair(userID, peer)
	q := store.New(s.pool)
	row, err := q.GetVisibleMessage(ctx, store.GetVisibleMessageParams{UserLow: low, UserHigh: high, ID: messageID, ViewerID: userID, PeerID: peer})
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrMessageNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("get message: %w", err)
	}
	m := fromRow(row)
	if err := s.attachMedia(ctx, q, []*Message{&m}); err != nil {
		return Message{}, err
	}
	return m, nil
}
