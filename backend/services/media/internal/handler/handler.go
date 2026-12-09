// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
)

type Handler struct {
	svc *service.Service
}

var _ mediav1connect.MediaServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) CreateUpload(ctx context.Context, req *mediav1.CreateUploadRequest) (*mediav1.CreateUploadResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	up, err := h.svc.CreateUpload(ctx, uid, int16(req.GetPurpose()))
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &mediav1.CreateUploadResponse{
		MediaId:      up.Media.ID,
		UploadUrl:    up.URL,
		FormFields:   up.Fields,
		MaxSizeBytes: up.MaxBytes,
		ExpireTime:   timestamppb.New(up.Expires),
	}, nil
}

func (h *Handler) CompleteUpload(ctx context.Context, req *mediav1.CompleteUploadRequest) (*mediav1.CompleteUploadResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	m, err := h.svc.CompleteUpload(ctx, uid, req.GetMediaId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &mediav1.CompleteUploadResponse{Media: h.toProto(m)}, nil
}

func (h *Handler) GetMedia(ctx context.Context, req *mediav1.GetMediaRequest) (*mediav1.GetMediaResponse, error) {
	m, err := h.svc.Get(ctx, req.GetMediaId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &mediav1.GetMediaResponse{Media: h.toProto(m)}, nil
}

func (h *Handler) BatchGetMedia(ctx context.Context, req *mediav1.BatchGetMediaRequest) (*mediav1.BatchGetMediaResponse, error) {
	ms, err := h.svc.BatchGet(ctx, req.GetMediaIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*mediav1.Media, len(ms))
	for i, m := range ms {
		out[i] = h.toProto(m)
	}
	return &mediav1.BatchGetMediaResponse{Media: out}, nil
}

func (h *Handler) toProto(m store.Media) *mediav1.Media {
	return &mediav1.Media{
		MediaId:    m.ID,
		OwnerId:    m.OwnerID,
		Purpose:    mediav1.MediaPurpose(m.Purpose),
		State:      mediav1.MediaState(m.State),
		Url:        h.svc.URL(m),
		Width:      m.Width,
		Height:     m.Height,
		CreateTime: timestamppb.New(m.CreatedAt),
		DurationMs: m.DurationMs,
		PosterUrl:  h.svc.PosterURL(m),
		Failure:    m.Failure,
	}
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrNotUploaded):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrUserDeleted):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("account has been deleted"))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
