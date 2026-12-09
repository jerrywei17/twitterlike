// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/types/known/timestamppb"

	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/service"
)

type Handler struct {
	svc      *service.Service
	listener *live.PGListener
	watch    live.WatchConfig
}

var _ dmv1connect.DirectMessageServiceHandler = (*Handler)(nil)

func New(svc *service.Service, l *live.PGListener, watch live.WatchConfig) *Handler {
	return &Handler{svc: svc, listener: l, watch: watch}
}

// toProto 轉換訊息；viewer 是目前使用者（決定 unsendable_until）。
func toProto(m service.Message, viewer int64) *dmv1.DirectMessage {
	out := &dmv1.DirectMessage{Id: m.ID, SenderId: m.SenderID, RecipientId: m.RecipientID, Text: m.Text, CreateTime: timestamppb.New(m.CreatedAt)}
	for _, a := range m.Media {
		out.Media = append(out.Media, &dmv1.DirectMessageMedia{MediaId: a.MediaID, Url: a.URL, Width: a.Width, Height: a.Height, AltText: a.AltText})
	}
	if !m.UnsentAt.IsZero() {
		out.UnsendTime = timestamppb.New(m.UnsentAt)
	}
	if until := service.UnsendableUntil(m, viewer); !until.IsZero() && time.Now().Before(until) {
		out.UnsendableUntil = timestamppb.New(until)
	}
	out.GroupId = m.GroupID
	if m.Event != nil {
		out.GroupEvent = &dmv1.GroupEvent{Type: m.Event.Type, TargetUserIds: m.Event.Targets, Name: m.Event.Name}
	}
	return out
}

func groupProto(g service.Group) *dmv1.Group {
	out := &dmv1.Group{Id: g.ID, Name: g.Name, CreateTime: timestamppb.New(g.CreatedAt)}
	for _, m := range g.Members {
		out.Members = append(out.Members, &dmv1.GroupMember{
			UserId: m.UserID, Admin: m.Admin, LastReadMessageId: m.LastReadID, JoinTime: timestamppb.New(m.JoinedAt),
		})
	}
	return out
}

// oneTarget：peer_user_id 與 group_id 必須剛好一個非 0。
func oneTarget(peer, group int64) error {
	if (peer == 0) == (group == 0) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("exactly one of peer_user_id/recipient_id and group_id is required"))
	}
	return nil
}

func (h *Handler) SendDirectMessage(ctx context.Context, req *dmv1.SendDirectMessageRequest) (*dmv1.SendDirectMessageResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	media := make([]service.MediaInput, len(req.GetMedia()))
	for i, in := range req.GetMedia() {
		media[i] = service.MediaInput{MediaID: in.GetMediaId(), AltText: in.GetAltText()}
	}
	if err := oneTarget(req.GetRecipientId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	var m service.Message
	if req.GetGroupId() != 0 {
		m, err = h.svc.SendGroup(ctx, uid, req.GetGroupId(), req.GetText(), media)
	} else {
		m, err = h.svc.Send(ctx, uid, req.GetRecipientId(), req.GetText(), media)
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.SendDirectMessageResponse{Message: toProto(m, uid)}, nil
}

func (h *Handler) ListConversations(ctx context.Context, req *dmv1.ListConversationsRequest) (*dmv1.ListConversationsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	requests := req.GetFolder() == dmv1.ConversationFolder_CONVERSATION_FOLDER_REQUESTS
	p, err := h.svc.Conversations(ctx, uid, requests, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &dmv1.ListConversationsResponse{NextPageToken: p.NextPageToken}
	for _, c := range p.Conversations {
		conv := &dmv1.Conversation{PeerUserId: c.PeerID, UnreadCount: c.Unread, Muted: c.Muted}
		if c.Group != nil {
			conv.Group = groupProto(*c.Group)
		}
		if c.LastMessage != nil {
			conv.LastMessage = toProto(*c.LastMessage, uid)
		}
		resp.Conversations = append(resp.Conversations, conv)
	}
	return resp, nil
}

func (h *Handler) ListDirectMessages(ctx context.Context, req *dmv1.ListDirectMessagesRequest) (*dmv1.ListDirectMessagesResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	if req.GetGroupId() != 0 {
		gp, err := h.svc.GroupMessages(ctx, uid, req.GetGroupId(), req.GetPageSize(), req.GetPageToken())
		if err != nil {
			return nil, toConnectError(ctx, err)
		}
		resp := &dmv1.ListDirectMessagesResponse{
			NextPageToken: gp.NextPageToken, CanSend: true, RequestState: dmv1.MessageRequestState_MESSAGE_REQUEST_STATE_NONE,
			Group: groupProto(gp.Group),
		}
		for _, m := range gp.Messages {
			resp.Messages = append(resp.Messages, toProto(m, uid))
		}
		return resp, nil
	}
	p, err := h.svc.Messages(ctx, uid, req.GetPeerUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &dmv1.ListDirectMessagesResponse{
		NextPageToken:         p.NextPageToken,
		PeerLastReadMessageId: p.PeerLastReadID,
		CanSend:               p.DeniedReason == dmv1.DmDeniedReason_DM_DENIED_REASON_UNSPECIFIED,
		DeniedReason:          p.DeniedReason,
		RequestState:          p.RequestState,
		Muted:                 p.Muted,
	}
	for _, m := range p.Messages {
		resp.Messages = append(resp.Messages, toProto(m, uid))
	}
	return resp, nil
}

func (h *Handler) UnsendDirectMessage(ctx context.Context, req *dmv1.UnsendDirectMessageRequest) (*dmv1.UnsendDirectMessageResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	var m service.Message
	if req.GetGroupId() != 0 {
		m, err = h.svc.UnsendGroup(ctx, uid, req.GetGroupId(), req.GetMessageId())
	} else {
		m, err = h.svc.Unsend(ctx, uid, req.GetPeerUserId(), req.GetMessageId())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.UnsendDirectMessageResponse{Message: toProto(m, uid)}, nil
}

func (h *Handler) CreateGroup(ctx context.Context, req *dmv1.CreateGroupRequest) (*dmv1.CreateGroupResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.CreateGroup(ctx, uid, req.GetMemberUserIds(), req.GetName())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.CreateGroupResponse{Group: groupProto(g)}, nil
}

func (h *Handler) GetGroup(ctx context.Context, req *dmv1.GetGroupRequest) (*dmv1.GetGroupResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.GetGroup(ctx, uid, req.GetGroupId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.GetGroupResponse{Group: groupProto(g)}, nil
}

func (h *Handler) RenameGroup(ctx context.Context, req *dmv1.RenameGroupRequest) (*dmv1.RenameGroupResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.RenameGroup(ctx, uid, req.GetGroupId(), req.GetName())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.RenameGroupResponse{Group: groupProto(g)}, nil
}

func (h *Handler) AddGroupMembers(ctx context.Context, req *dmv1.AddGroupMembersRequest) (*dmv1.AddGroupMembersResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.AddMembers(ctx, uid, req.GetGroupId(), req.GetUserIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.AddGroupMembersResponse{Group: groupProto(g)}, nil
}

func (h *Handler) RemoveGroupMember(ctx context.Context, req *dmv1.RemoveGroupMemberRequest) (*dmv1.RemoveGroupMemberResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.RemoveMember(ctx, uid, req.GetGroupId(), req.GetUserId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.RemoveGroupMemberResponse{Group: groupProto(g)}, nil
}

func (h *Handler) SetGroupAdmin(ctx context.Context, req *dmv1.SetGroupAdminRequest) (*dmv1.SetGroupAdminResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	g, err := h.svc.SetAdmin(ctx, uid, req.GetGroupId(), req.GetUserId(), req.GetAdmin())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.SetGroupAdminResponse{Group: groupProto(g)}, nil
}

func (h *Handler) LeaveGroup(ctx context.Context, req *dmv1.LeaveGroupRequest) (*dmv1.LeaveGroupResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.LeaveGroup(ctx, uid, req.GetGroupId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.LeaveGroupResponse{}, nil
}

func (h *Handler) SetTyping(ctx context.Context, req *dmv1.SetTypingRequest) (*dmv1.SetTypingResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	if req.GetGroupId() != 0 {
		err = h.svc.SetGroupTyping(ctx, uid, req.GetGroupId(), req.GetTyping())
	} else {
		err = h.svc.SetTyping(ctx, uid, req.GetPeerUserId(), req.GetTyping())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.SetTypingResponse{}, nil
}

func typingProto(ts []service.Typing) []*dmv1.TypingIndicator {
	out := make([]*dmv1.TypingIndicator, len(ts))
	for i, t := range ts {
		out[i] = &dmv1.TypingIndicator{UserId: t.UserID, ExpireTime: timestamppb.New(t.Expires), GroupId: t.GroupID}
	}
	return out
}

// GetDirectMessage 是內部服務用（gateway 不開放）。
func (h *Handler) GetDirectMessage(ctx context.Context, req *dmv1.GetDirectMessageRequest) (*dmv1.GetDirectMessageResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	var m service.Message
	if req.GetGroupId() != 0 {
		m, err = h.svc.GetGroupMessage(ctx, uid, req.GetGroupId(), req.GetMessageId())
	} else {
		m, err = h.svc.GetMessage(ctx, uid, req.GetPeerUserId(), req.GetMessageId())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.GetDirectMessageResponse{Message: toProto(m, uid)}, nil
}

func (h *Handler) DeleteDirectMessage(ctx context.Context, req *dmv1.DeleteDirectMessageRequest) (*dmv1.DeleteDirectMessageResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	if req.GetGroupId() != 0 {
		err = h.svc.DeleteGroupMessage(ctx, uid, req.GetGroupId(), req.GetMessageId())
	} else {
		err = h.svc.DeleteMessage(ctx, uid, req.GetPeerUserId(), req.GetMessageId())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.DeleteDirectMessageResponse{}, nil
}

func (h *Handler) DeleteConversation(ctx context.Context, req *dmv1.DeleteConversationRequest) (*dmv1.DeleteConversationResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	if req.GetGroupId() != 0 {
		err = h.svc.DeleteGroupConversation(ctx, uid, req.GetGroupId())
	} else {
		err = h.svc.DeleteConversation(ctx, uid, req.GetPeerUserId())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.DeleteConversationResponse{}, nil
}

func (h *Handler) AcceptMessageRequest(ctx context.Context, req *dmv1.AcceptMessageRequestRequest) (*dmv1.AcceptMessageRequestResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.AcceptRequest(ctx, uid, req.GetPeerUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.AcceptMessageRequestResponse{}, nil
}

func (h *Handler) GetDirectMessageSettings(ctx context.Context, _ *dmv1.GetDirectMessageSettingsRequest) (*dmv1.GetDirectMessageSettingsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	st, err := h.svc.GetSettings(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.GetDirectMessageSettingsResponse{Settings: &dmv1.DirectMessageSettings{AllowMessageRequests: st.AllowMessageRequests}}, nil
}

func (h *Handler) UpdateDirectMessageSettings(ctx context.Context, req *dmv1.UpdateDirectMessageSettingsRequest) (*dmv1.UpdateDirectMessageSettingsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetSettings() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("settings is required"))
	}
	st, err := h.svc.UpdateSettings(ctx, uid, service.Settings{AllowMessageRequests: req.GetSettings().GetAllowMessageRequests()})
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.UpdateDirectMessageSettingsResponse{Settings: &dmv1.DirectMessageSettings{AllowMessageRequests: st.AllowMessageRequests}}, nil
}

func (h *Handler) MarkConversationRead(ctx context.Context, req *dmv1.MarkConversationReadRequest) (*dmv1.MarkConversationReadResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := oneTarget(req.GetPeerUserId(), req.GetGroupId()); err != nil {
		return nil, err
	}
	if req.GetGroupId() != 0 {
		err = h.svc.MarkGroupRead(ctx, uid, req.GetGroupId(), req.GetUpToMessageId())
	} else {
		err = h.svc.MarkRead(ctx, uid, req.GetPeerUserId(), req.GetUpToMessageId())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.MarkConversationReadResponse{}, nil
}

func (h *Handler) GetUnreadConversationCount(ctx context.Context, _ *dmv1.GetUnreadConversationCountRequest) (*dmv1.GetUnreadConversationCountResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	n, err := h.svc.UnreadConversations(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	reqs, err := h.svc.Requests(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.GetUnreadConversationCountResponse{Count: n, RequestCount: reqs}, nil
}

func (h *Handler) WatchInbox(ctx context.Context, _ *dmv1.WatchInboxRequest, stream *connect.ServerStream[dmv1.WatchInboxResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	err = h.svc.WatchInbox(ctx, h.listener, h.watch, uid, func(s service.InboxState) error {
		return stream.Send(&dmv1.WatchInboxResponse{
			UnreadConversationCount: s.UnreadConversations, LatestMessageId: s.LatestMessageID, ReadVersion: s.ReadVersion,
			ChangeVersion: s.ChangeVersion, RequestCount: s.Requests, Typing: typingProto(s.Typing()),
		})
	})
	if err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func toConnectError(ctx context.Context, err error) error {
	var denied *service.DeniedError
	var addDenied *service.AddDeniedError
	switch {
	case errors.As(err, &addDenied):
		cerr := connect.NewError(connect.CodePermissionDenied, err)
		if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{
			Reason: addDenied.Reason.String(), Domain: "twitterlike",
			Metadata: map[string]string{"user_id": strconv.FormatInt(addDenied.UserID, 10)},
		}); derr == nil {
			cerr.AddDetail(d)
		}
		return cerr
	case errors.Is(err, service.ErrGroupNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrNotGroupAdmin):
		return withReason(connect.CodePermissionDenied, err, "NOT_GROUP_ADMIN")
	case errors.Is(err, service.ErrGroupFull):
		return withReason(connect.CodeFailedPrecondition, err, "GROUP_FULL")
	case errors.As(err, &denied):
		return withReason(connect.CodePermissionDenied, err, denied.Reason.String())
	case errors.Is(err, service.ErrMessageNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrNotSender):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, service.ErrUnsendWindowClosed):
		return withReason(connect.CodeFailedPrecondition, err, "UNSEND_WINDOW_CLOSED")
	case errors.Is(err, service.ErrRequestTextOnly):
		return withReason(connect.CodeFailedPrecondition, err, "MESSAGE_REQUEST_TEXT_ONLY")
	case errors.Is(err, service.ErrMediaNotUsable):
		return withReason(connect.CodeFailedPrecondition, err, "MEDIA_NOT_USABLE")
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrUserDeleted):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("direct messages temporarily unavailable"))
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}

// withReason 附上 ErrorInfo（domain "twitterlike"），客戶端依 reason 分辨原因。
func withReason(code connect.Code, err error, reason string) error {
	cerr := connect.NewError(code, err)
	if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{Reason: reason, Domain: "twitterlike"}); derr == nil {
		cerr.AddDetail(d)
	}
	return cerr
}
