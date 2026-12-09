package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

// visibleGroupMessage 回傳成員 userID 看得到的群組訊息（加入之後、沒有刪除、傳送者未停權）；看不到時 ErrMessageNotFound。
func visibleGroupMessage(ctx context.Context, q *store.Queries, userID, groupID, messageID int64) (store.GroupMessage, error) {
	m, err := q.GetVisibleGroupMessage(ctx, store.GetVisibleGroupMessageParams{ViewerID: userID, GroupID: groupID, ID: messageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.GroupMessage{}, ErrMessageNotFound
	}
	if err != nil {
		return store.GroupMessage{}, fmt.Errorf("get message: %w", err)
	}
	return m, nil
}

func validGroupMessageArgs(groupID, messageID int64) error {
	if groupID <= 0 || messageID <= 0 {
		return fmt.Errorf("%w: invalid group_id or message_id", ErrInvalidArgument)
	}
	return nil
}

// UnsendGroup 由 userID 收回群組中自己傳送的訊息（對所有成員）：清除文字、刪除圖片（DirectMessageUnsent 讓 media 刪除檔案），
// 並讓所有成員的收件匣重新取得。已收回時直接回傳；系統訊息不能收回（ErrNotSender）。
func (s *Service) UnsendGroup(ctx context.Context, userID, groupID, messageID int64) (Message, error) {
	if err := validGroupMessageArgs(groupID, messageID); err != nil {
		return Message{}, err
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return Message{}, err
	}
	var out store.GroupMessage
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, userID); err != nil {
			return err
		}
		q := store.New(tx)
		// 鎖定群組：與退出、群組刪除互斥
		if _, err := lockMember(ctx, q, groupID, userID); errors.Is(err, ErrGroupNotFound) {
			return ErrMessageNotFound
		} else if err != nil {
			return err
		}
		m, err := visibleGroupMessage(ctx, q, userID, groupID, messageID)
		if err != nil {
			return err
		}
		if m.SenderID != userID || m.Kind != 0 {
			return ErrNotSender
		}
		if m.UnsentAt.Valid {
			out = m
			return nil
		}
		now := s.nowUTC()
		if now.After(m.CreatedAt.Add(UnsendWindow)) {
			return ErrUnsendWindowClosed
		}
		if out, err = q.UnsendGroupMessage(ctx, store.UnsendGroupMessageParams{
			GroupID: groupID, ID: messageID, UnsentAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return fmt.Errorf("unsend: %w", err)
		}
		mediaIDs, err := q.DeleteMediaOfGroupMessage(ctx, store.DeleteMediaOfGroupMessageParams{GroupID: groupID, MessageID: messageID})
		if err != nil {
			return fmt.Errorf("delete media: %w", err)
		}
		if err := q.TouchGroupMembers(ctx, groupID); err != nil {
			return fmt.Errorf("touch members: %w", err)
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicDMEvents, Key: []byte(strconv.FormatInt(userID, 10)),
			Event: &eventsv1.DirectMessageUnsent{
				EventId: eventID, MessageId: messageID, SenderId: userID, GroupId: groupID,
				MediaIds: mediaIDs, CreateTime: timestamppb.New(now),
			},
		})
	})
	if err != nil {
		return Message{}, err
	}
	return fromGroupRow(out), nil
}

// DeleteGroupMessage 讓成員 userID 不再看到群組中的一則訊息（只對自己；系統訊息也可以）。
func (s *Service) DeleteGroupMessage(ctx context.Context, userID, groupID, messageID int64) error {
	if err := validGroupMessageArgs(groupID, messageID); err != nil {
		return err
	}
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := visibleGroupMessage(ctx, q, userID, groupID, messageID); err != nil {
			// 已刪除的也看不到：確認是否已經刪除過（冪等）
			if errors.Is(err, ErrMessageNotFound) && s.alreadyHidden(ctx, q, userID, groupID, messageID) {
				return nil
			}
			return err
		}
		n, err := q.HideGroupMessage(ctx, store.HideGroupMessageParams{UserID: userID, GroupID: groupID, MessageID: messageID})
		if err != nil {
			return fmt.Errorf("hide message: %w", err)
		}
		if n == 0 {
			return nil
		}
		return q.TouchGroupMember(ctx, store.TouchGroupMemberParams{GroupID: groupID, UserID: userID})
	})
}

// alreadyHidden：userID 仍是成員，且已刪除過這則訊息。
func (s *Service) alreadyHidden(ctx context.Context, q *store.Queries, userID, groupID, messageID int64) bool {
	if _, err := q.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: userID}); err != nil {
		return false
	}
	hidden, err := q.IsGroupMessageHidden(ctx, store.IsGroupMessageHiddenParams{UserID: userID, GroupID: groupID, MessageID: messageID})
	return err == nil && hidden
}

// DeleteGroupConversation 讓成員 userID 不再看到群組目前的所有訊息（只對自己，仍是成員），群組在有新訊息前不出現在列表；也標示為已讀。
// 不是成員時不動作。
func (s *Service) DeleteGroupConversation(ctx context.Context, userID, groupID int64) error {
	if groupID <= 0 {
		return fmt.Errorf("%w: invalid group_id", ErrInvalidArgument)
	}
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.ClearGroupConversation(ctx, store.ClearGroupConversationParams{GroupID: groupID, UserID: userID})
		if err != nil {
			return fmt.Errorf("clear conversation: %w", err)
		}
		if n == 0 {
			return nil
		}
		return q.NotifyGroupMembers(ctx, groupID) // 已讀位置可能前進
	})
}

// GetGroupMessage 回傳成員 userID 看得到的一則群組訊息（含圖片）。
func (s *Service) GetGroupMessage(ctx context.Context, userID, groupID, messageID int64) (Message, error) {
	if err := validGroupMessageArgs(groupID, messageID); err != nil {
		return Message{}, err
	}
	q := store.New(s.pool)
	row, err := visibleGroupMessage(ctx, q, userID, groupID, messageID)
	if err != nil {
		return Message{}, err
	}
	m := fromGroupRow(row)
	if err := s.attachGroupMedia(ctx, q, []*Message{&m}); err != nil {
		return Message{}, err
	}
	return m, nil
}
