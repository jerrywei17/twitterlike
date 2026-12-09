package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

const (
	// MaxGroupMembers 是群組人數上限（含建立者）；MinGroupMembers 是建立時的下限。
	MaxGroupMembers    = 50
	MinGroupMembers    = 3
	MaxGroupNameLength = 50
)

var (
	// ErrGroupNotFound：群組不存在，或目前使用者不是成員。
	ErrGroupNotFound = errors.New("group not found")
	// ErrNotGroupAdmin：需要管理員。
	ErrNotGroupAdmin = errors.New("only group admins can do this")
	// ErrGroupFull：超過 MaxGroupMembers。
	ErrGroupFull = errors.New("group is full")
)

// AddDeniedError：不能把 UserID 加入群組（加入者不能直接傳訊息給他）。
type AddDeniedError struct {
	UserID int64
	Reason dmv1.DmDeniedReason
}

func (e *AddDeniedError) Error() string {
	return fmt.Sprintf("cannot add user %d to group: %s", e.UserID, e.Reason)
}

// GroupEvent 是群組系統訊息的內容。
type GroupEvent struct {
	Type    dmv1.GroupEventType
	Targets []int64
	Name    string
}

type Group struct {
	ID        int64
	Name      string
	CreatedAt time.Time
	Members   []GroupMember
}

type GroupMember struct {
	UserID     int64
	Admin      bool
	LastReadID int64
	JoinedAt   time.Time
}

func validateGroupName(name string) error {
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: name is not valid UTF-8", ErrInvalidArgument)
	}
	if n := utf8.RuneCountInString(name); n > MaxGroupNameLength {
		return fmt.Errorf("%w: name is %d characters, max %d", ErrInvalidArgument, n, MaxGroupNameLength)
	}
	return nil
}

// validateUserIDs：不重複、不含 self、皆為正數，數量在 [minN, maxN]。
func validateUserIDs(self int64, ids []int64, minN, maxN int) error {
	if len(ids) < minN || len(ids) > maxN {
		return fmt.Errorf("%w: need %d-%d users", ErrInvalidArgument, minN, maxN)
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || id == self || seen[id] {
			return fmt.Errorf("%w: invalid or duplicate user id %d", ErrInvalidArgument, id)
		}
		seen[id] = true
	}
	return nil
}

// checkCanAdd：adder 必須能直接傳訊息給每一位（封鎖、停權、不存在、只能以訊息請求傳送都不行）。
func (s *Service) checkCanAdd(ctx context.Context, q *store.Queries, adder int64, users []int64) error {
	for _, u := range users {
		reason, asRequest, err := s.denied(ctx, q, adder, u)
		if err != nil {
			return err
		}
		if asRequest && reason == dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED {
			reason = dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED
		}
		if reason != dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED {
			return &AddDeniedError{UserID: u, Reason: reason}
		}
	}
	return nil
}

func (s *Service) nowUTC() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

// insertEvent 寫入一則系統訊息並更新群組的最新訊息，回傳訊息 ID。
func (s *Service) insertEvent(ctx context.Context, q *store.Queries, groupID, actor int64, ev GroupEvent, now time.Time) (int64, error) {
	id, err := s.ids.Next()
	if err != nil {
		return 0, err
	}
	targets := ev.Targets
	if targets == nil {
		targets = []int64{}
	}
	if err := q.InsertGroupMessage(ctx, store.InsertGroupMessageParams{
		GroupID: groupID, ID: id, SenderID: actor, Kind: int16(ev.Type), TargetIds: targets, Text: ev.Name, CreatedAt: now,
	}); err != nil {
		return 0, fmt.Errorf("insert group event: %w", err)
	}
	if err := q.BumpGroup(ctx, store.BumpGroupParams{ID: groupID, MessageID: id}); err != nil {
		return 0, fmt.Errorf("bump group: %w", err)
	}
	return id, nil
}

// lockMember 鎖定群組（同一群組的成員變更依序進行）並回傳 userID 的成員資料；不是成員時 ErrGroupNotFound。
func lockMember(ctx context.Context, q *store.Queries, groupID, userID int64) (store.GroupMember, error) {
	if _, err := q.LockGroup(ctx, groupID); errors.Is(err, pgx.ErrNoRows) {
		return store.GroupMember{}, ErrGroupNotFound
	} else if err != nil {
		return store.GroupMember{}, fmt.Errorf("lock group: %w", err)
	}
	m, err := q.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.GroupMember{}, ErrGroupNotFound
	}
	if err != nil {
		return store.GroupMember{}, fmt.Errorf("get member: %w", err)
	}
	return m, nil
}

// CreateGroup 由 creator 建立群組（creator 為管理員）。
func (s *Service) CreateGroup(ctx context.Context, creator int64, members []int64, name string) (Group, error) {
	if err := validateUserIDs(creator, members, MinGroupMembers-1, MaxGroupMembers-1); err != nil {
		return Group{}, err
	}
	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}
	if err := s.checkCanAdd(ctx, store.New(s.pool), creator, members); err != nil {
		return Group{}, err
	}
	groupID, err := s.ids.Next()
	if err != nil {
		return Group{}, err
	}
	now := s.nowUTC()
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, append([]int64{creator}, members...)...); err != nil {
			return err
		}
		q := store.New(tx)
		if err := q.InsertGroup(ctx, store.InsertGroupParams{ID: groupID, Name: name, LastMessageID: 0, CreatedAt: now}); err != nil {
			return fmt.Errorf("insert group: %w", err)
		}
		msgID, err := s.insertEvent(ctx, q, groupID, creator, GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_CREATED, Targets: members}, now)
		if err != nil {
			return err
		}
		for _, u := range append([]int64{creator}, members...) {
			read := int64(0)
			if u == creator {
				read = msgID
			}
			if err := q.InsertGroupMember(ctx, store.InsertGroupMemberParams{
				GroupID: groupID, UserID: u, IsAdmin: u == creator, JoinedMessageID: msgID, JoinedAt: now, LastReadMessageID: read,
			}); err != nil {
				return fmt.Errorf("insert member: %w", err)
			}
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
	if err != nil {
		return Group{}, err
	}
	return s.loadGroup(ctx, store.New(s.pool), groupID)
}

// GetGroup 回傳 userID 所在的群組。
func (s *Service) GetGroup(ctx context.Context, userID, groupID int64) (Group, error) {
	q := store.New(s.pool)
	if _, err := q.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: userID}); errors.Is(err, pgx.ErrNoRows) {
		return Group{}, ErrGroupNotFound
	} else if err != nil {
		return Group{}, fmt.Errorf("get member: %w", err)
	}
	return s.loadGroup(ctx, q, groupID)
}

func (s *Service) loadGroup(ctx context.Context, q *store.Queries, groupID int64) (Group, error) {
	g, err := q.GetGroup(ctx, groupID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Group{}, ErrGroupNotFound
	}
	if err != nil {
		return Group{}, fmt.Errorf("get group: %w", err)
	}
	rows, err := q.ListGroupMembers(ctx, groupID)
	if err != nil {
		return Group{}, fmt.Errorf("list members: %w", err)
	}
	out := Group{ID: g.ID, Name: g.Name, CreatedAt: g.CreatedAt}
	for _, m := range rows {
		out.Members = append(out.Members, memberFromRow(m))
	}
	return out, nil
}

func memberFromRow(m store.GroupMember) GroupMember {
	return GroupMember{UserID: m.UserID, Admin: m.IsAdmin, LastReadID: m.LastReadMessageID, JoinedAt: m.JoinedAt}
}

// groupOp 在鎖定群組的交易中執行 fn（actor 必須是成員；admin 為 true 時必須是管理員），成功後回傳最新的群組。
func (s *Service) groupOp(ctx context.Context, actor, groupID int64, admin bool, fn func(tx pgx.Tx, q *store.Queries, now time.Time) error) (Group, error) {
	now := s.nowUTC()
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, actor); err != nil {
			return err
		}
		q := store.New(tx)
		me, err := lockMember(ctx, q, groupID, actor)
		if err != nil {
			return err
		}
		if admin && !me.IsAdmin {
			return ErrNotGroupAdmin
		}
		return fn(tx, q, now)
	})
	if err != nil {
		return Group{}, err
	}
	return s.loadGroup(ctx, store.New(s.pool), groupID)
}

// RenameGroup 改名（管理員）。名稱沒有改變時不產生系統訊息。
func (s *Service) RenameGroup(ctx context.Context, actor, groupID int64, name string) (Group, error) {
	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}
	return s.groupOp(ctx, actor, groupID, true, func(tx pgx.Tx, q *store.Queries, now time.Time) error {
		g, err := q.GetGroup(ctx, groupID)
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		if g.Name == name {
			return nil
		}
		if err := q.RenameGroup(ctx, store.RenameGroupParams{ID: groupID, Name: name}); err != nil {
			return fmt.Errorf("rename: %w", err)
		}
		if _, err := s.insertEvent(ctx, q, groupID, actor, GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_RENAMED, Name: name}, now); err != nil {
			return err
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}

// AddMembers 由 actor（任何成員）加入 users。已是成員的略過。
func (s *Service) AddMembers(ctx context.Context, actor, groupID int64, users []int64) (Group, error) {
	if err := validateUserIDs(actor, users, 1, MaxGroupMembers-2); err != nil {
		return Group{}, err
	}
	q0 := store.New(s.pool)
	// 先確認是成員（不是成員時不洩漏能否加入的資訊），再向 graph 確認能否加入
	if _, err := q0.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: actor}); errors.Is(err, pgx.ErrNoRows) {
		return Group{}, ErrGroupNotFound
	} else if err != nil {
		return Group{}, fmt.Errorf("get member: %w", err)
	}
	existing, err := q0.ListGroupMembers(ctx, groupID)
	if err != nil {
		return Group{}, fmt.Errorf("list members: %w", err)
	}
	isMember := map[int64]bool{}
	for _, m := range existing {
		isMember[m.UserID] = true
	}
	var candidates []int64
	for _, u := range users {
		if !isMember[u] {
			candidates = append(candidates, u)
		}
	}
	if err := s.checkCanAdd(ctx, q0, actor, candidates); err != nil {
		return Group{}, err
	}
	return s.groupOp(ctx, actor, groupID, false, func(tx pgx.Tx, q *store.Queries, now time.Time) error {
		members, err := q.ListGroupMembers(ctx, groupID)
		if err != nil {
			return fmt.Errorf("list members: %w", err)
		}
		in := map[int64]bool{}
		for _, m := range members {
			in[m.UserID] = true
		}
		var add []int64
		for _, u := range candidates {
			if !in[u] {
				add = append(add, u)
			}
		}
		if len(add) == 0 {
			return nil
		}
		if len(members)+len(add) > MaxGroupMembers {
			return ErrGroupFull
		}
		if err := tombstone.Guard(ctx, tx, add...); err != nil {
			return err
		}
		msgID, err := s.insertEvent(ctx, q, groupID, actor, GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBERS_ADDED, Targets: add}, now)
		if err != nil {
			return err
		}
		for _, u := range add {
			if err := q.InsertGroupMember(ctx, store.InsertGroupMemberParams{
				GroupID: groupID, UserID: u, JoinedMessageID: msgID, JoinedAt: now,
			}); err != nil {
				return fmt.Errorf("insert member: %w", err)
			}
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}

// RemoveMember 由管理員移除 target。target 不是成員時不動作。
func (s *Service) RemoveMember(ctx context.Context, actor, groupID, target int64) (Group, error) {
	if target == actor || target <= 0 {
		return Group{}, fmt.Errorf("%w: cannot remove yourself; use LeaveGroup", ErrInvalidArgument)
	}
	return s.groupOp(ctx, actor, groupID, true, func(tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.DeleteGroupMember(ctx, store.DeleteGroupMemberParams{GroupID: groupID, UserID: target})
		if err != nil {
			return fmt.Errorf("delete member: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := q.TouchInbox(ctx, target); err != nil {
			return fmt.Errorf("touch inbox: %w", err)
		}
		if _, err := q.DeleteGroupTyping(ctx, store.DeleteGroupTypingParams{GroupID: groupID, UserID: target}); err != nil {
			return fmt.Errorf("delete typing: %w", err)
		}
		if _, err := s.insertEvent(ctx, q, groupID, actor, GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBER_REMOVED, Targets: []int64{target}}, now); err != nil {
			return err
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}

// SetAdmin 由管理員設定或取消 target 的管理員。不能取消自己。
func (s *Service) SetAdmin(ctx context.Context, actor, groupID, target int64, admin bool) (Group, error) {
	if target <= 0 || (target == actor && !admin) {
		return Group{}, fmt.Errorf("%w: cannot revoke your own admin role", ErrInvalidArgument)
	}
	return s.groupOp(ctx, actor, groupID, true, func(tx pgx.Tx, q *store.Queries, now time.Time) error {
		if _, err := q.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: target}); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: %d is not a member", ErrInvalidArgument, target)
		} else if err != nil {
			return fmt.Errorf("get member: %w", err)
		}
		n, err := q.SetGroupAdmin(ctx, store.SetGroupAdminParams{GroupID: groupID, UserID: target, IsAdmin: admin})
		if err != nil {
			return fmt.Errorf("set admin: %w", err)
		}
		if n == 0 {
			return nil
		}
		typ := dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_REVOKED
		if admin {
			typ = dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_GRANTED
		}
		if _, err := s.insertEvent(ctx, q, groupID, actor, GroupEvent{Type: typ, Targets: []int64{target}}, now); err != nil {
			return err
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}

// LeaveGroup：actor 退出。最後一位管理員退出時最早加入的成員成為管理員；最後一位成員退出時刪除群組。不是成員時不動作。
func (s *Service) LeaveGroup(ctx context.Context, actor, groupID int64) error {
	_, err := s.groupOp(ctx, actor, groupID, false, func(tx pgx.Tx, q *store.Queries, now time.Time) error {
		if _, err := q.DeleteGroupMember(ctx, store.DeleteGroupMemberParams{GroupID: groupID, UserID: actor}); err != nil {
			return fmt.Errorf("delete member: %w", err)
		}
		if err := q.TouchInbox(ctx, actor); err != nil {
			return fmt.Errorf("touch inbox: %w", err)
		}
		if _, err := q.DeleteGroupTyping(ctx, store.DeleteGroupTypingParams{GroupID: groupID, UserID: actor}); err != nil {
			return fmt.Errorf("delete typing: %w", err)
		}
		return s.afterLeave(ctx, tx, groupID, actor, &GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_MEMBER_LEFT}, now)
	})
	if errors.Is(err, ErrGroupNotFound) {
		return nil
	}
	return err
}

// afterLeave：成員離開後寫入系統訊息（ev 為 nil 時不寫）、必要時指定新管理員；
// 沒有成員時刪除群組，並寫入 DirectMessageGroupDeleted（media 刪除群組訊息的圖片）。
func (s *Service) afterLeave(ctx context.Context, tx pgx.Tx, groupID, actor int64, ev *GroupEvent, now time.Time) error {
	q := store.New(tx)
	rest, err := q.ListGroupMembers(ctx, groupID)
	if err != nil {
		return fmt.Errorf("list members: %w", err)
	}
	if len(rest) == 0 {
		if err := q.DeleteGroup(ctx, groupID); err != nil {
			return fmt.Errorf("delete group: %w", err)
		}
		eventID, err := s.ids.Next()
		if err != nil {
			return err
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicDMEvents, Key: []byte(strconv.FormatInt(groupID, 10)),
			Event: &eventsv1.DirectMessageGroupDeleted{EventId: eventID, GroupId: groupID, CreateTime: timestamppb.New(now)},
		})
	}
	if ev != nil {
		if _, err := s.insertEvent(ctx, q, groupID, actor, *ev, now); err != nil {
			return err
		}
	}
	if !slices.ContainsFunc(rest, func(m store.GroupMember) bool { return m.IsAdmin }) {
		next := rest[0] // 依加入順序
		if _, err := q.SetGroupAdmin(ctx, store.SetGroupAdminParams{GroupID: groupID, UserID: next.UserID, IsAdmin: true}); err != nil {
			return fmt.Errorf("promote: %w", err)
		}
		if _, err := s.insertEvent(ctx, q, groupID, 0, GroupEvent{Type: dmv1.GroupEventType_GROUP_EVENT_TYPE_ADMIN_GRANTED, Targets: []int64{next.UserID}}, now); err != nil {
			return err
		}
	}
	return q.NotifyGroupMembers(ctx, groupID)
}

// SendGroup 由成員 sender 在群組中傳訊息。
func (s *Service) SendGroup(ctx context.Context, sender, groupID int64, text string, mediaIn []MediaInput) (Message, error) {
	if err := validateText(text, len(mediaIn) > 0); err != nil {
		return Message{}, err
	}
	if err := validateMediaInputs(mediaIn); err != nil {
		return Message{}, err
	}
	q0 := store.New(s.pool)
	if _, err := q0.GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: sender}); errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrGroupNotFound
	} else if err != nil {
		return Message{}, fmt.Errorf("get member: %w", err)
	}
	media, err := s.resolveMedia(ctx, sender, mediaIn)
	if err != nil {
		return Message{}, err
	}
	id, err := s.ids.Next()
	if err != nil {
		return Message{}, err
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return Message{}, err
	}
	out := Message{ID: id, SenderID: sender, GroupID: groupID, Text: text, CreatedAt: s.nowUTC(), Media: media}
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, sender); err != nil {
			return err
		}
		q := store.New(tx)
		// 鎖定期間仍是成員（與退出、移除互斥）
		if _, err := lockMember(ctx, q, groupID, sender); err != nil {
			return err
		}
		if err := q.InsertGroupMessage(ctx, store.InsertGroupMessageParams{
			GroupID: groupID, ID: id, SenderID: sender, TargetIds: []int64{}, Text: text, CreatedAt: out.CreatedAt,
		}); err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		mediaIDs := make([]int64, len(media))
		for i, m := range media {
			mediaIDs[i] = m.MediaID
			if err := insertMediaUse(ctx, q, m.MediaID); err != nil {
				return err
			}
			if err := q.InsertGroupMessageMedia(ctx, store.InsertGroupMessageMediaParams{
				GroupID: groupID, MessageID: id, Position: int16(i), MediaID: m.MediaID, AltText: m.AltText, Width: m.Width, Height: m.Height,
			}); err != nil {
				return fmt.Errorf("insert media: %w", err)
			}
		}
		if err := q.BumpGroup(ctx, store.BumpGroupParams{ID: groupID, MessageID: id}); err != nil {
			return fmt.Errorf("bump group: %w", err)
		}
		if err := q.AdvanceGroupReadOnSend(ctx, store.AdvanceGroupReadOnSendParams{GroupID: groupID, UserID: sender, MessageID: id}); err != nil {
			return fmt.Errorf("advance read: %w", err)
		}
		if _, err := q.DeleteGroupTyping(ctx, store.DeleteGroupTypingParams{GroupID: groupID, UserID: sender}); err != nil {
			return fmt.Errorf("delete typing: %w", err)
		}
		if err := q.NotifyGroupMembers(ctx, groupID); err != nil {
			return err
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicDMEvents, Key: []byte(strconv.FormatInt(sender, 10)),
			Event: &eventsv1.DirectMessageSent{
				EventId: eventID, MessageId: id, SenderId: sender, GroupId: groupID,
				MediaIds: mediaIDs, CreateTime: timestamppb.New(out.CreatedAt),
			},
		})
	})
	if err != nil {
		return Message{}, err
	}
	return out, nil
}

// insertMediaUse 記錄媒體已使用；已用在別的訊息時 ErrMediaNotUsable。
func insertMediaUse(ctx context.Context, q *store.Queries, mediaID int64) error {
	err := q.InsertMediaUse(ctx, mediaID)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %d is already used in another message", ErrMediaNotUsable, mediaID)
	}
	if err != nil {
		return fmt.Errorf("insert media use: %w", err)
	}
	return nil
}

func fromGroupRow(m store.GroupMessage) Message {
	out := Message{ID: m.ID, SenderID: m.SenderID, GroupID: m.GroupID, Text: m.Text, CreatedAt: m.CreatedAt}
	if m.UnsentAt.Valid {
		out.UnsentAt = m.UnsentAt.Time
	}
	if m.Kind != 0 {
		out.Event = &GroupEvent{Type: dmv1.GroupEventType(m.Kind), Targets: m.TargetIds, Name: m.Text}
		out.Text = ""
	}
	return out
}

// GroupMessagePage 是群組的一頁訊息。
type GroupMessagePage struct {
	Messages      []Message
	NextPageToken string
	Group         Group
}

// GroupMessages 回傳成員 userID 看得到的群組訊息，最新在前。
func (s *Service) GroupMessages(ctx context.Context, userID, groupID int64, pageSize int32, pageToken string) (GroupMessagePage, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, DefaultMessagePageSize, MaxMessagePageSize)
	if err != nil {
		return GroupMessagePage{}, err
	}
	g, err := s.GetGroup(ctx, userID, groupID)
	if err != nil {
		return GroupMessagePage{}, err
	}
	q := store.New(s.pool)
	rows, err := q.ListGroupMessages(ctx, store.ListGroupMessagesParams{ViewerID: userID, GroupID: groupID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return GroupMessagePage{}, fmt.Errorf("list messages: %w", err)
	}
	page := GroupMessagePage{Group: g}
	if len(rows) > int(limit) {
		rows = rows[:limit]
		page.NextPageToken = pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].ID)
	}
	for _, r := range rows {
		page.Messages = append(page.Messages, fromGroupRow(r))
	}
	msgs := make([]*Message, len(page.Messages))
	for i := range page.Messages {
		msgs[i] = &page.Messages[i]
	}
	if err := s.attachGroupMedia(ctx, q, msgs); err != nil {
		return GroupMessagePage{}, err
	}
	return page, nil
}

// MarkGroupRead 把群組中 id <= upTo 的訊息標示為已讀（0 表示全部），並通知其他成員（已讀位置）。
func (s *Service) MarkGroupRead(ctx context.Context, userID, groupID, upTo int64) error {
	if upTo < 0 {
		return fmt.Errorf("%w: up_to_message_id must be >= 0", ErrInvalidArgument)
	}
	if upTo == 0 {
		upTo = math.MaxInt64
	}
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.AdvanceGroupRead(ctx, store.AdvanceGroupReadParams{UpToID: upTo, GroupID: groupID, UserID: userID})
		if err != nil {
			return fmt.Errorf("mark read: %w", err)
		}
		if n == 0 {
			return nil
		}
		return q.NotifyGroupMembers(ctx, groupID)
	})
}
