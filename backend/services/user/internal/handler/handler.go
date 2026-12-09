// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/user/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/user/internal/store"
)

type Handler struct {
	svc *service.Service
}

var _ userv1connect.UserServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) GetMe(ctx context.Context, _ *userv1.GetMeRequest) (*userv1.GetMeResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.GetMe(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.GetMeResponse{Profile: toProto(p)}, nil
}

func (h *Handler) UpdateProfile(ctx context.Context, req *userv1.UpdateProfileRequest) (*userv1.UpdateProfileResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.UpdateProfileFields(ctx, uid, service.ProfileUpdate{
		DisplayName: req.DisplayName, Bio: req.Bio, Location: req.Location, Website: req.Website,
	})
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.UpdateProfileResponse{Profile: toProto(p)}, nil
}

func (h *Handler) ChangeHandle(ctx context.Context, req *userv1.ChangeHandleRequest) (*userv1.ChangeHandleResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.ChangeHandle(ctx, uid, req.GetHandle())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.ChangeHandleResponse{Profile: toProto(p)}, nil
}

func (h *Handler) SetAvatar(ctx context.Context, req *userv1.SetAvatarRequest) (*userv1.SetAvatarResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.SetAvatar(ctx, uid, req.GetMediaId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.SetAvatarResponse{Profile: toProto(p)}, nil
}

func (h *Handler) RemoveAvatar(ctx context.Context, _ *userv1.RemoveAvatarRequest) (*userv1.RemoveAvatarResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.RemoveAvatar(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.RemoveAvatarResponse{Profile: toProto(p)}, nil
}

func (h *Handler) SetBanner(ctx context.Context, req *userv1.SetBannerRequest) (*userv1.SetBannerResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.SetBanner(ctx, uid, req.GetMediaId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.SetBannerResponse{Profile: toProto(p)}, nil
}

func (h *Handler) RemoveBanner(ctx context.Context, _ *userv1.RemoveBannerRequest) (*userv1.RemoveBannerResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.RemoveBanner(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.RemoveBannerResponse{Profile: toProto(p)}, nil
}

func (h *Handler) CheckHandleAvailability(ctx context.Context, req *userv1.CheckHandleAvailabilityRequest) (*userv1.CheckHandleAvailabilityResponse, error) {
	uid, _ := authctx.UserID(ctx)
	ok, reason, err := h.svc.CheckHandle(ctx, uid, req.GetHandle())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.CheckHandleAvailabilityResponse{Available: ok, Reason: reason}, nil
}

func (h *Handler) GetProfile(ctx context.Context, req *userv1.GetProfileRequest) (*userv1.GetProfileResponse, error) {
	p, err := h.svc.Get(ctx, req.GetUserId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.GetProfileResponse{Profile: toProto(p)}, nil
}

func (h *Handler) GetProfileByHandle(ctx context.Context, req *userv1.GetProfileByHandleRequest) (*userv1.GetProfileByHandleResponse, error) {
	p, err := h.svc.GetByHandle(ctx, req.GetHandle())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &userv1.GetProfileByHandleResponse{Profile: toProto(p)}, nil
}

func (h *Handler) BatchGetProfiles(ctx context.Context, req *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error) {
	ps, err := h.svc.BatchGet(ctx, req.GetUserIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*userv1.Profile, len(ps))
	for i, p := range ps {
		out[i] = toProto(p)
	}
	return &userv1.BatchGetProfilesResponse{Profiles: out}, nil
}

func (h *Handler) BatchGetProfilesByHandle(ctx context.Context, req *userv1.BatchGetProfilesByHandleRequest) (*userv1.BatchGetProfilesByHandleResponse, error) {
	ps, err := h.svc.BatchGetByHandle(ctx, req.GetHandles())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*userv1.Profile, len(ps))
	for i, p := range ps {
		out[i] = toProto(p)
	}
	return &userv1.BatchGetProfilesByHandleResponse{Profiles: out}, nil
}

func toProto(p store.Profile) *userv1.Profile {
	return &userv1.Profile{
		UserId:      p.UserID,
		Handle:      p.Handle,
		DisplayName: p.DisplayName,
		Bio:         p.Bio,
		AvatarUrl:   p.AvatarUrl,
		CreateTime:  timestamppb.New(p.CreatedAt),
		Protected:   p.Protected,
		Location:    p.Location,
		Website:     p.Website,
		BannerUrl:   p.BannerUrl,
		Suspended:   p.Suspended,
	}
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrProfileNotReady):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrHandleTaken):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, service.ErrMediaNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrMediaNotUsable):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("temporarily unavailable, please retry"))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}

func (h *Handler) SearchUsers(ctx context.Context, req *userv1.SearchUsersRequest) (*userv1.SearchUsersResponse, error) {
	p, err := h.svc.Search(ctx, req.GetQuery(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*userv1.Profile, len(p.Profiles))
	for i, x := range p.Profiles {
		out[i] = toProto(x)
	}
	return &userv1.SearchUsersResponse{Profiles: out, NextPageToken: p.NextPageToken}, nil
}
