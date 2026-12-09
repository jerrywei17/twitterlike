// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1/notificationv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/services/notification/internal/service"
)

type Handler struct {
	svc      *service.Service
	listener *live.PGListener
	watch    live.WatchConfig
}

var _ notificationv1connect.NotificationServiceHandler = (*Handler)(nil)

func New(svc *service.Service, l *live.PGListener, watch live.WatchConfig) *Handler {
	return &Handler{svc: svc, listener: l, watch: watch}
}

func (h *Handler) WatchUnreadNotificationCount(ctx context.Context, _ *notificationv1.WatchUnreadNotificationCountRequest, stream *connect.ServerStream[notificationv1.WatchUnreadNotificationCountResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	err = h.svc.WatchUnread(ctx, h.listener, h.watch, uid, func(n int64) error {
		return stream.Send(&notificationv1.WatchUnreadNotificationCountResponse{Count: n})
	})
	if err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func (h *Handler) ListNotifications(ctx context.Context, req *notificationv1.ListNotificationsRequest) (*notificationv1.ListNotificationsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.List(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &notificationv1.ListNotificationsResponse{Notifications: p.Notifications, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) GetUnreadNotificationCount(ctx context.Context, _ *notificationv1.GetUnreadNotificationCountRequest) (*notificationv1.GetUnreadNotificationCountResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	n, err := h.svc.UnreadCount(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &notificationv1.GetUnreadNotificationCountResponse{Count: n}, nil
}

func (h *Handler) MarkNotificationsRead(ctx context.Context, req *notificationv1.MarkNotificationsReadRequest) (*notificationv1.MarkNotificationsReadResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.MarkRead(ctx, uid, req.GetUpToId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &notificationv1.MarkNotificationsReadResponse{}, nil
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("notifications temporarily unavailable"))
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
