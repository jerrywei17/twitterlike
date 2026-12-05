// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/types/known/timestamppb"

	dmv1 "github.com/twitterlike/backend/gen/twitterlike/dm/v1"
	"github.com/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/twitterlike/backend/libs/authctx"
	"github.com/twitterlike/backend/libs/live"
	"github.com/twitterlike/backend/services/dm/internal/service"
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

func toProto(m service.Message) *dmv1.DirectMessage {
	out := &dmv1.DirectMessage{Id: m.ID, SenderId: m.SenderID, RecipientId: m.RecipientID, Text: m.Text, CreateTime: timestamppb.New(m.CreatedAt)}
	for _, a := range m.Media {
		out.Media = append(out.Media, &dmv1.DirectMessageMedia{MediaId: a.MediaID, Url: a.URL, Width: a.Width, Height: a.Height, AltText: a.AltText})
	}
	return out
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
	m, err := h.svc.Send(ctx, uid, req.GetRecipientId(), req.GetText(), media)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &dmv1.SendDirectMessageResponse{Message: toProto(m)}, nil
}

func (h *Handler) ListConversations(ctx context.Context, req *dmv1.ListConversationsRequest) (*dmv1.ListConversationsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.Conversations(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &dmv1.ListConversationsResponse{NextPageToken: p.NextPageToken}
	for _, c := range p.Conversations {
		resp.Conversations = append(resp.Conversations, &dmv1.Conversation{PeerUserId: c.PeerID, LastMessage: toProto(c.LastMessage), UnreadCount: c.Unread})
	}
	return resp, nil
}

func (h *Handler) ListDirectMessages(ctx context.Context, req *dmv1.ListDirectMessagesRequest) (*dmv1.ListDirectMessagesResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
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
	}
	for _, m := range p.Messages {
		resp.Messages = append(resp.Messages, toProto(m))
	}
	return resp, nil
}

func (h *Handler) MarkConversationRead(ctx context.Context, req *dmv1.MarkConversationReadRequest) (*dmv1.MarkConversationReadResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.MarkRead(ctx, uid, req.GetPeerUserId(), req.GetUpToMessageId()); err != nil {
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
	return &dmv1.GetUnreadConversationCountResponse{Count: n}, nil
}

func (h *Handler) WatchInbox(ctx context.Context, _ *dmv1.WatchInboxRequest, stream *connect.ServerStream[dmv1.WatchInboxResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	err = h.svc.WatchInbox(ctx, h.listener, h.watch, uid, func(s service.InboxState) error {
		return stream.Send(&dmv1.WatchInboxResponse{
			UnreadConversationCount: s.UnreadConversations, LatestMessageId: s.LatestMessageID, ReadVersion: s.ReadVersion,
		})
	})
	if err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func toConnectError(ctx context.Context, err error) error {
	var denied *service.DeniedError
	switch {
	case errors.As(err, &denied):
		return withReason(connect.CodePermissionDenied, err, denied.Reason.String())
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
