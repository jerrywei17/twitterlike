// Package service 是一對一私訊的業務邏輯。
//
// 對話以 (user_low, user_high) 識別；每位參與者在 participants 各有一列（收件匣排序、已讀位置）。
// 能否傳送在送出時同步向 graph（封鎖、追蹤）與 user（對象是否存在）確認，不保存副本。
package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

const (
	MaxTextLength = 1000
	MaxUnread     = 99

	DefaultMessagePageSize      = 30
	MaxMessagePageSize          = 100
	DefaultConversationPageSize = 20
	MaxConversationPageSize     = 50

	pageTokenPrefix = "dm1:"

	// TopicDMEvents 是 dm 事件的 Kafka topic。
	TopicDMEvents = "dm.events.v1"
)

var (
	ErrNotFound        = errors.New("user not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUpstream        = errors.New("upstream unavailable")
	ErrUserDeleted     = tombstone.ErrUserDeleted
)

// DeniedError：不能傳訊息給對方（見 dmv1.DmDeniedReason）。
type DeniedError struct{ Reason dmv1.DmDeniedReason }

func (e *DeniedError) Error() string { return "direct message not allowed: " + e.Reason.String() }

type Graph interface {
	GetRelationships(context.Context, *graphv1.GetRelationshipsRequest) (*graphv1.GetRelationshipsResponse, error)
}

type Users interface {
	GetProfile(context.Context, *userv1.GetProfileRequest) (*userv1.GetProfileResponse, error)
}

type IDGenerator interface {
	Next() (int64, error)
}

type Service struct {
	pool  *pgxpool.Pool
	ids   IDGenerator
	graph Graph
	users Users
	media MediaClient
	now   func() time.Time
}

func New(pool *pgxpool.Pool, ids IDGenerator, graph Graph, users Users) *Service {
	return &Service{pool: pool, ids: ids, graph: graph, users: users, now: time.Now}
}

// WithMedia 啟用附加圖片；未設定時附加圖片的訊息一律失敗。
func (s *Service) WithMedia(m MediaClient) *Service {
	s.media = m
	return s
}

func pair(a, b int64) (low, high int64) {
	if a < b {
		return a, b
	}
	return b, a
}

// Message 是一則訊息（不含對話鍵）。
type Message struct {
	ID, SenderID, RecipientID int64
	Text                      string
	CreatedAt                 time.Time
	// 附加的圖片，依順序。
	Media []MessageMedia
	// 收回的時間；零值表示沒有收回。
	UnsentAt time.Time
	// 群組訊息時非 0（RecipientID 為 0）。
	GroupID int64
	// 群組的系統訊息時有值。
	Event *GroupEvent
}

func fromRow(m store.Message) Message {
	recipient := m.UserLow
	if m.SenderID == m.UserLow {
		recipient = m.UserHigh
	}
	out := Message{ID: m.ID, SenderID: m.SenderID, RecipientID: recipient, Text: m.Text, CreatedAt: m.CreatedAt}
	if m.UnsentAt.Valid {
		out.UnsentAt = m.UnsentAt.Time
	}
	return out
}

// Send 由 sender 傳訊息給 recipient，可附加圖片（附加圖片時 text 可以是空字串）。
// 同一交易寫入 DirectMessageSent 事件（media 服務據此記錄圖片已在使用中）。
func (s *Service) Send(ctx context.Context, sender, recipient int64, text string, mediaIn []MediaInput) (Message, error) {
	if sender == recipient {
		return Message{}, fmt.Errorf("%w: cannot message yourself", ErrInvalidArgument)
	}
	if err := validateText(text, len(mediaIn) > 0); err != nil {
		return Message{}, err
	}
	if err := validateMediaInputs(mediaIn); err != nil {
		return Message{}, err
	}
	if _, err := s.users.GetProfile(ctx, &userv1.GetProfileRequest{UserId: recipient}); err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return Message{}, ErrNotFound
		}
		return Message{}, fmt.Errorf("%w: user: %w", ErrUpstream, err)
	}
	reason, asRequest, err := s.denied(ctx, store.New(s.pool), sender, recipient)
	if err != nil {
		return Message{}, err
	}
	if reason != dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED {
		return Message{}, &DeniedError{Reason: reason}
	}
	if asRequest && len(mediaIn) > 0 {
		return Message{}, ErrRequestTextOnly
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
	low, high := pair(sender, recipient)
	row := store.Message{UserLow: low, UserHigh: high, ID: id, SenderID: sender, Text: text, CreatedAt: s.now().UTC().Truncate(time.Microsecond)}
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, sender, recipient); err != nil {
			return err
		}
		q := store.New(tx)
		if err := q.InsertMessage(ctx, store.InsertMessageParams{
			UserLow: low, UserHigh: high, ID: id, SenderID: sender, Text: text, CreatedAt: row.CreatedAt,
		}); err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		mediaIDs := make([]int64, len(media))
		for i, m := range media {
			mediaIDs[i] = m.MediaID
			if err := insertMediaUse(ctx, q, m.MediaID); err != nil {
				return err
			}
			err := q.InsertMessageMedia(ctx, store.InsertMessageMediaParams{
				UserLow: low, UserHigh: high, MessageID: id, Position: int16(i),
				MediaID: m.MediaID, AltText: m.AltText, Width: m.Width, Height: m.Height,
			})
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
				return fmt.Errorf("%w: %d is already used in another message", ErrMediaNotUsable, m.MediaID)
			}
			if err != nil {
				return fmt.Errorf("insert media: %w", err)
			}
		}
		// 固定順序更新兩列，同時互傳時不會死結
		for _, u := range []int64{low, high} {
			peer := high
			if u == high {
				peer = low
			}
			// 收件者那一列：訊息請求時進入他的「訊息請求」；傳送者自己那一列一律在收件匣（回覆即接受）
			isRequest := u == recipient && asRequest
			if u == sender { // 傳出後不再顯示「正在輸入」
				if err := q.DeleteTyping(ctx, store.DeleteTypingParams{UserID: sender, PeerID: recipient}); err != nil {
					return fmt.Errorf("delete typing: %w", err)
				}
			}
			if err := q.UpsertParticipant(ctx, store.UpsertParticipantParams{UserID: u, PeerID: peer, MessageID: id, IsSender: u == sender, IsRequest: isRequest}); err != nil {
				return fmt.Errorf("upsert participant: %w", err)
			}
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicDMEvents, Key: []byte(strconv.FormatInt(sender, 10)),
			Event: &eventsv1.DirectMessageSent{
				EventId: eventID, MessageId: id, SenderId: sender, RecipientId: recipient,
				MediaIds: mediaIDs, CreateTime: timestamppb.New(row.CreatedAt),
			},
		})
	})
	if err != nil {
		return Message{}, err
	}
	out := fromRow(row)
	out.Media = media
	return out, nil
}

// denied 回傳 sender 不能傳給 recipient 的原因（可以傳時為 UNSPECIFIED），以及可以傳時是否成為訊息請求。
// 可直接傳：recipient 追蹤 sender、曾傳訊息給 sender、或已接受 sender 的請求；否則 recipient 接受訊息請求時以請求傳送。
// graph 以 sender 的身分查詢（GetRelationships 是「目前使用者」與對方的關係）。
func (s *Service) denied(ctx context.Context, q *store.Queries, sender, recipient int64) (dmv1.DmDeniedReason, bool, error) {
	if suspended, err := q.IsSuspended(ctx, recipient); err != nil {
		return 0, false, fmt.Errorf("check suspended: %w", err)
	} else if suspended {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_SUSPENDED, false, nil
	}
	resp, err := s.graph.GetRelationships(authctx.WithUserID(ctx, sender), &graphv1.GetRelationshipsRequest{UserIds: []int64{recipient}})
	if err != nil {
		return 0, false, fmt.Errorf("%w: graph: %w", ErrUpstream, err)
	}
	var rel *graphv1.Relationship
	for _, r := range resp.GetRelationships() {
		if r.GetUserId() == recipient {
			rel = r
		}
	}
	if rel.GetBlocking() || rel.GetBlockedBy() {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_BLOCKED, false, nil
	}
	if rel.GetFollowedBy() {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED, false, nil
	}
	low, high := pair(sender, recipient)
	replied, err := q.HasMessageFrom(ctx, store.HasMessageFromParams{UserLow: low, UserHigh: high, SenderID: recipient})
	if err != nil {
		return 0, false, fmt.Errorf("check messages: %w", err)
	}
	if replied {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED, false, nil
	}
	if p, err := q.GetParticipant(ctx, store.GetParticipantParams{UserID: recipient, PeerID: sender}); err == nil && !p.IsRequest {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED, false, nil // 已接受
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("get participant: %w", err)
	}
	allow, err := s.allowsRequests(ctx, q, recipient)
	if err != nil {
		return 0, false, err
	}
	if allow {
		return dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED, true, nil
	}
	return dmv1.DmDeniedReason_DM_DENIED_REASON_NOT_ALLOWED, false, nil
}

// validateText：沒有附加圖片時不可為空白。
func validateText(text string, hasMedia bool) error {
	if !utf8.ValidString(text) {
		return fmt.Errorf("%w: text is not valid UTF-8", ErrInvalidArgument)
	}
	if strings.TrimSpace(text) == "" && !hasMedia {
		return fmt.Errorf("%w: text is empty", ErrInvalidArgument)
	}
	if n := utf8.RuneCountInString(text); n > MaxTextLength {
		return fmt.Errorf("%w: text is %d characters, max %d", ErrInvalidArgument, n, MaxTextLength)
	}
	return nil
}

// Conversation 是收件匣中的一個對話。
type Conversation struct {
	PeerID int64
	// 自己看得到的最新一則；都刪除了時為 nil。
	LastMessage *Message
	Unread      int32
	Muted       bool // 自己靜音了對方
	// 群組對話時有值（PeerID 為 0）。
	Group *Group
	// 排序與分頁用：對話的最新訊息 ID。
	lastID int64
}

type ConversationPage struct {
	Conversations []Conversation
	NextPageToken string
}

// Conversations 回傳 userID 的對話（收件匣含群組），最近有訊息的在前。
// 一對一與群組的訊息 ID 來自同一個產生器，各取一頁後依最新訊息 ID 合併。
func (s *Service) Conversations(ctx context.Context, userID int64, requests bool, pageSize int32, pageToken string) (ConversationPage, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, DefaultConversationPageSize, MaxConversationPageSize)
	if err != nil {
		return ConversationPage{}, err
	}
	q := store.New(s.pool)
	convs, err := s.directConversations(ctx, q, userID, requests, cursor, limit+1)
	if err != nil {
		return ConversationPage{}, err
	}
	if !requests {
		groups, err := s.groupConversations(ctx, q, userID, cursor, limit+1)
		if err != nil {
			return ConversationPage{}, err
		}
		convs = append(convs, groups...)
		slices.SortFunc(convs, func(a, b Conversation) int { return cmp.Compare(b.lastID, a.lastID) })
	}
	var page ConversationPage
	if len(convs) > int(limit) {
		convs = convs[:limit]
		page.NextPageToken = pagetoken.Encode(pageTokenPrefix, convs[len(convs)-1].lastID)
	}
	page.Conversations = convs
	return page, nil
}

func (s *Service) directConversations(ctx context.Context, q *store.Queries, userID int64, requests bool, cursor int64, maxRows int32) ([]Conversation, error) {
	rows, err := q.ListConversations(ctx, store.ListConversationsParams{UserID: userID, Requests: requests, BeforeID: cursor, MaxRows: maxRows})
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	peers := make([]int64, len(rows))
	for i, r := range rows {
		peers[i] = r.PeerID
	}
	unread := map[int64]int32{}
	counts, err := q.UnreadCounts(ctx, store.UnreadCountsParams{UserID: userID, PeerIds: peers, MaxCount: MaxUnread})
	if err != nil {
		return nil, fmt.Errorf("unread counts: %w", err)
	}
	for _, c := range counts {
		unread[c.PeerID] = c.Unread
	}
	var out []Conversation
	var last []*Message
	for _, r := range rows {
		c := Conversation{PeerID: r.PeerID, Unread: unread[r.PeerID], Muted: r.Muted, lastID: r.LastMessageID}
		if r.ShownID != 0 { // 自己看得到的最新一則
			recipient := r.PeerID
			if r.SenderID == r.PeerID {
				recipient = userID
			}
			c.LastMessage = &Message{ID: r.ShownID, SenderID: r.SenderID, RecipientID: recipient, Text: r.Text, CreatedAt: r.CreatedAt}
			if r.UnsentAt.Valid {
				c.LastMessage.UnsentAt = r.UnsentAt.Time
			}
		}
		out = append(out, c)
	}
	for i := range out {
		if out[i].LastMessage != nil {
			last = append(last, out[i].LastMessage)
		}
	}
	if err := s.attachMedia(ctx, q, last); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) groupConversations(ctx context.Context, q *store.Queries, userID, cursor int64, maxRows int32) ([]Conversation, error) {
	rows, err := q.ListGroupConversations(ctx, store.ListGroupConversationsParams{UserID: userID, BeforeID: cursor, MaxRows: maxRows})
	if err != nil {
		return nil, fmt.Errorf("list group conversations: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	unread := map[int64]int32{}
	counts, err := q.GroupUnreadCounts(ctx, store.GroupUnreadCountsParams{UserID: userID, GroupIds: ids, MaxCount: MaxUnread})
	if err != nil {
		return nil, fmt.Errorf("group unread counts: %w", err)
	}
	for _, c := range counts {
		unread[c.GroupID] = c.Unread
	}
	members := map[int64][]GroupMember{}
	ms, err := q.ListMembersOfGroups(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	for _, m := range ms {
		members[m.GroupID] = append(members[m.GroupID], memberFromRow(m))
	}
	var out []Conversation
	for _, r := range rows {
		c := Conversation{
			Unread: unread[r.ID], lastID: r.LastMessageID,
			Group: &Group{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, Members: members[r.ID]},
		}
		if r.ShownID != 0 {
			m := fromGroupRow(store.GroupMessage{
				GroupID: r.ID, ID: r.ShownID, SenderID: r.SenderID, Kind: r.Kind, TargetIds: r.TargetIds, Text: r.Text,
				CreatedAt: r.MsgCreatedAt, UnsentAt: r.UnsentAt,
			})
			c.LastMessage = &m
		}
		out = append(out, c)
	}
	var last []*Message
	for i := range out {
		if out[i].LastMessage != nil {
			last = append(last, out[i].LastMessage)
		}
	}
	if err := s.attachGroupMedia(ctx, q, last); err != nil {
		return nil, err
	}
	return out, nil
}

type MessagePage struct {
	Messages       []Message
	NextPageToken  string
	PeerLastReadID int64
	DeniedReason   dmv1.DmDeniedReason // UNSPECIFIED 表示可以傳
	RequestState   dmv1.MessageRequestState
	Muted          bool
}

// Messages 回傳 userID 與 peer 的訊息，最新在前。
func (s *Service) Messages(ctx context.Context, userID, peer int64, pageSize int32, pageToken string) (MessagePage, error) {
	if userID == peer || peer <= 0 {
		return MessagePage{}, fmt.Errorf("%w: invalid peer_user_id", ErrInvalidArgument)
	}
	limit, cursor, err := pageArgs(pageSize, pageToken, DefaultMessagePageSize, MaxMessagePageSize)
	if err != nil {
		return MessagePage{}, err
	}
	q := store.New(s.pool)
	low, high := pair(userID, peer)
	rows, err := q.ListMessages(ctx, store.ListMessagesParams{UserLow: low, UserHigh: high, BeforeID: cursor, ViewerID: userID, PeerID: peer, MaxRows: limit + 1})
	if err != nil {
		return MessagePage{}, fmt.Errorf("list messages: %w", err)
	}
	var page MessagePage
	if len(rows) > int(limit) {
		rows = rows[:limit]
		page.NextPageToken = pagetoken.Encode(pageTokenPrefix, rows[len(rows)-1].ID)
	}
	for _, r := range rows {
		page.Messages = append(page.Messages, fromRow(r))
	}
	msgs := make([]*Message, len(page.Messages))
	for i := range page.Messages {
		msgs[i] = &page.Messages[i]
	}
	if err := s.attachMedia(ctx, q, msgs); err != nil {
		return MessagePage{}, err
	}
	page.RequestState = dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_NONE
	if p, err := q.GetParticipant(ctx, store.GetParticipantParams{UserID: peer, PeerID: userID}); err == nil {
		if p.IsRequest {
			page.RequestState = dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_SENT // 對方接受前看不到已讀
		} else {
			page.PeerLastReadID = p.LastReadMessageID
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return MessagePage{}, fmt.Errorf("get participant: %w", err)
	}
	if p, err := q.GetParticipant(ctx, store.GetParticipantParams{UserID: userID, PeerID: peer}); err == nil && p.IsRequest {
		page.RequestState = dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_RECEIVED
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return MessagePage{}, fmt.Errorf("get participant: %w", err)
	}
	if page.Muted, err = q.IsMuted(ctx, store.IsMutedParams{UserID: userID, MutedID: peer}); err != nil {
		return MessagePage{}, fmt.Errorf("is muted: %w", err)
	}
	var asRequest bool
	if page.DeniedReason, asRequest, err = s.denied(ctx, q, userID, peer); err != nil {
		return MessagePage{}, err
	}
	if asRequest && page.RequestState == dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_NONE {
		page.RequestState = dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_SENT // 還沒傳，但傳出去會是請求
	}
	return page, nil
}

// MarkRead 把與 peer 的對話中 id <= upTo 的訊息標示為已讀；0 表示全部。
func (s *Service) MarkRead(ctx context.Context, userID, peer, upTo int64) error {
	if upTo < 0 {
		return fmt.Errorf("%w: up_to_message_id must be >= 0", ErrInvalidArgument)
	}
	if upTo == 0 {
		upTo = math.MaxInt64
	}
	if _, err := store.New(s.pool).AdvanceRead(ctx, store.AdvanceReadParams{UpToID: upTo, UserID: userID, PeerID: peer}); err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	return nil
}

// UnreadConversations 回傳有未讀訊息的對話數（一對一與群組，上限 MaxUnread）。
func (s *Service) UnreadConversations(ctx context.Context, userID int64) (int64, error) {
	q := store.New(s.pool)
	n, err := q.CountUnreadConversations(ctx, store.CountUnreadConversationsParams{UserID: userID, MaxCount: MaxUnread})
	if err != nil {
		return 0, err
	}
	g, err := q.CountUnreadGroups(ctx, store.CountUnreadGroupsParams{UserID: userID, MaxCount: MaxUnread})
	if err != nil {
		return 0, err
	}
	return min(n+g, MaxUnread), nil
}

func pageArgs(pageSize int32, pageToken string, def, maxSize int32) (limit int32, cursor int64, err error) {
	switch {
	case pageSize == 0:
		pageSize = def
	case pageSize < 0 || pageSize > maxSize:
		return 0, 0, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, maxSize)
	}
	if pageToken == "" {
		return pageSize, math.MaxInt64, nil
	}
	cursor, err = pagetoken.Decode(pageTokenPrefix, pageToken)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return pageSize, cursor, nil
}
