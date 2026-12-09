// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	timelinev1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1/timelinev1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/live"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type Handler struct {
	svc   *service.Service
	sub   *store.Subscriber
	watch live.WatchConfig
}

var _ timelinev1connect.TimelineServiceHandler = (*Handler)(nil)

func New(svc *service.Service, sub *store.Subscriber, watch live.WatchConfig) *Handler {
	return &Handler{svc: svc, sub: sub, watch: watch}
}

func (h *Handler) WatchHomeTimeline(ctx context.Context, req *timelinev1.WatchHomeTimelineRequest, stream *connect.ServerStream[timelinev1.WatchHomeTimelineResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	err = h.svc.WatchHome(ctx, h.sub, h.watch, uid, req.GetSinceTweetId(), func(n int32) error {
		return stream.Send(&timelinev1.WatchHomeTimelineResponse{NewItemCount: n})
	})
	if err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func (h *Handler) WatchListTimeline(ctx context.Context, req *timelinev1.WatchListTimelineRequest, stream *connect.ServerStream[timelinev1.WatchListTimelineResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	err = h.svc.WatchList(ctx, h.sub, h.watch, uid, req.GetListId(), req.GetSinceTweetId(), func(n int32) error {
		return stream.Send(&timelinev1.WatchListTimelineResponse{NewItemCount: n})
	})
	if err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func (h *Handler) GetHomeTimeline(ctx context.Context, req *timelinev1.GetHomeTimelineRequest) (*timelinev1.GetHomeTimelineResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.Home(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &timelinev1.GetHomeTimelineResponse{Items: p.Items, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) GetListTimeline(ctx context.Context, req *timelinev1.GetListTimelineRequest) (*timelinev1.GetListTimelineResponse, error) {
	viewer, _ := authctx.UserID(ctx)
	p, err := h.svc.ListTimeline(ctx, viewer, req.GetListId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &timelinev1.GetListTimelineResponse{Items: p.Items, NextPageToken: p.NextPageToken}, nil
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrListNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("timeline temporarily unavailable"))
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
