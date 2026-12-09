// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/service"
)

type Handler struct {
	svc *service.Service
}

var _ graphv1connect.GraphServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Follow(ctx context.Context, req *graphv1.FollowRequest) (*graphv1.FollowResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	requested, err := h.svc.FollowOrRequest(ctx, uid, req.GetUserId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.FollowResponse{Requested: requested}, nil
}

func (h *Handler) Unfollow(ctx context.Context, req *graphv1.UnfollowRequest) (*graphv1.UnfollowResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unfollow(ctx, uid, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.UnfollowResponse{}, nil
}

func (h *Handler) ListFollowers(ctx context.Context, req *graphv1.ListFollowersRequest) (*graphv1.ListFollowersResponse, error) {
	viewer, _ := authctx.UserID(ctx)
	p, err := h.svc.ListFollowers(ctx, viewer, req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListFollowersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListFollowing(ctx context.Context, req *graphv1.ListFollowingRequest) (*graphv1.ListFollowingResponse, error) {
	viewer, _ := authctx.UserID(ctx)
	p, err := h.svc.ListFollowing(ctx, viewer, req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListFollowingResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) GetFollowCounts(ctx context.Context, req *graphv1.GetFollowCountsRequest) (*graphv1.GetFollowCountsResponse, error) {
	c, err := h.svc.GetCounts(ctx, req.GetUserId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.GetFollowCountsResponse{FollowersCount: c.Followers, FollowingCount: c.Following}, nil
}

func (h *Handler) GetRelationships(ctx context.Context, req *graphv1.GetRelationshipsRequest) (*graphv1.GetRelationshipsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := h.svc.GetRelationships(ctx, uid, req.GetUserIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*graphv1.Relationship, len(rs))
	for i, r := range rs {
		out[i] = &graphv1.Relationship{
			FollowRequested: r.Requested, FollowRequestedBy: r.RequestedBy, Protected: r.Protected,
			UserId: r.UserID, Following: r.Following, FollowedBy: r.FollowedBy,
			Blocking: r.Blocking, BlockedBy: r.BlockedBy, Muting: r.Muting,
		}
	}
	return &graphv1.GetRelationshipsResponse{Relationships: out}, nil
}

func (h *Handler) ListPopularFollowing(ctx context.Context, req *graphv1.ListPopularFollowingRequest) (*graphv1.ListPopularFollowingResponse, error) {
	ids, err := h.svc.ListPopularFollowing(ctx, req.GetUserId(), req.GetMinFollowersCount())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListPopularFollowingResponse{UserIds: ids}, nil
}

func (h *Handler) ListSuggestedUsers(ctx context.Context, req *graphv1.ListSuggestedUsersRequest) (*graphv1.ListSuggestedUsersResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	sgs, err := h.svc.Suggest(ctx, uid, req.GetLimit())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &graphv1.ListSuggestedUsersResponse{}
	for _, sg := range sgs {
		resp.Users = append(resp.Users, &graphv1.SuggestedUser{
			UserId: sg.UserID, Reason: graphv1.SuggestionReason(sg.Reason),
			FollowedByCount: sg.FollowedByCount, FollowedByUserIds: sg.FollowedBy,
		})
	}
	return resp, nil
}

// pairAction 執行需要登入的「目前使用者對 user_id」操作。
func pairAction(ctx context.Context, target int64, fn func(context.Context, int64, int64) error) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	if err := fn(ctx, uid, target); err != nil {
		return toConnectError(ctx, err)
	}
	return nil
}

func (h *Handler) Block(ctx context.Context, req *graphv1.BlockRequest) (*graphv1.BlockResponse, error) {
	return &graphv1.BlockResponse{}, pairAction(ctx, req.GetUserId(), h.svc.Block)
}

func (h *Handler) Unblock(ctx context.Context, req *graphv1.UnblockRequest) (*graphv1.UnblockResponse, error) {
	return &graphv1.UnblockResponse{}, pairAction(ctx, req.GetUserId(), h.svc.Unblock)
}

func (h *Handler) DismissSuggestion(ctx context.Context, req *graphv1.DismissSuggestionRequest) (*graphv1.DismissSuggestionResponse, error) {
	return &graphv1.DismissSuggestionResponse{}, pairAction(ctx, req.GetUserId(), h.svc.DismissSuggestion)
}

func (h *Handler) Mute(ctx context.Context, req *graphv1.MuteRequest) (*graphv1.MuteResponse, error) {
	return &graphv1.MuteResponse{}, pairAction(ctx, req.GetUserId(), h.svc.Mute)
}

func (h *Handler) Unmute(ctx context.Context, req *graphv1.UnmuteRequest) (*graphv1.UnmuteResponse, error) {
	return &graphv1.UnmuteResponse{}, pairAction(ctx, req.GetUserId(), h.svc.Unmute)
}

func (h *Handler) ListBlockedUsers(ctx context.Context, req *graphv1.ListBlockedUsersRequest) (*graphv1.ListBlockedUsersResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.ListBlocked(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListBlockedUsersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListMutedUsers(ctx context.Context, req *graphv1.ListMutedUsersRequest) (*graphv1.ListMutedUsersResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.ListMuted(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListMutedUsersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) FilterHiddenUsers(ctx context.Context, req *graphv1.FilterHiddenUsersRequest) (*graphv1.FilterHiddenUsersResponse, error) {
	ids, err := h.svc.FilterHidden(ctx, req.GetUserId(), req.GetUserIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.FilterHiddenUsersResponse{HiddenUserIds: ids}, nil
}

// ListFollowerIds 與 ListFollowingIds 是內部服務用（gateway 不開放），不檢查受保護的帳號。
func (h *Handler) ListFollowerIds(ctx context.Context, req *graphv1.ListFollowerIdsRequest) (*graphv1.ListFollowerIdsResponse, error) {
	p, err := h.svc.ListFollowers(ctx, service.Internal, req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListFollowerIdsResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListFollowingIds(ctx context.Context, req *graphv1.ListFollowingIdsRequest) (*graphv1.ListFollowingIdsResponse, error) {
	p, err := h.svc.ListFollowing(ctx, service.Internal, req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListFollowingIdsResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) GetPrivacySettings(ctx context.Context, _ *graphv1.GetPrivacySettingsRequest) (*graphv1.GetPrivacySettingsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.IsProtected(ctx, uid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.GetPrivacySettingsResponse{Protected: p}, nil
}

func (h *Handler) UpdatePrivacySettings(ctx context.Context, req *graphv1.UpdatePrivacySettingsRequest) (*graphv1.UpdatePrivacySettingsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.UpdatePrivacy(ctx, uid, req.GetProtected()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.UpdatePrivacySettingsResponse{Protected: req.GetProtected()}, nil
}

func (h *Handler) ListFollowRequests(ctx context.Context, req *graphv1.ListFollowRequestsRequest) (*graphv1.ListFollowRequestsResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.ListFollowRequests(ctx, uid, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.ListFollowRequestsResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) AcceptFollowRequest(ctx context.Context, req *graphv1.AcceptFollowRequestRequest) (*graphv1.AcceptFollowRequestResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.AcceptFollowRequest(ctx, uid, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.AcceptFollowRequestResponse{}, nil
}

func (h *Handler) DeclineFollowRequest(ctx context.Context, req *graphv1.DeclineFollowRequestRequest) (*graphv1.DeclineFollowRequestResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.DeclineFollowRequest(ctx, uid, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &graphv1.DeclineFollowRequestResponse{}, nil
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrUserDeleted):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("account has been deleted"))
	case errors.Is(err, service.ErrProtected):
		return withReason(connect.CodePermissionDenied, err, "PROTECTED")
	case errors.Is(err, service.ErrBlocked):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, service.ErrFollowLimit), errors.Is(err, service.ErrBlockLimit), errors.Is(err, service.ErrMuteLimit):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}

// withReason 附上 google.rpc.ErrorInfo（domain twitterlike），讓客戶端依 reason 顯示訊息。
func withReason(code connect.Code, err error, reason string) error {
	cerr := connect.NewError(code, err)
	if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{Reason: reason, Domain: "twitterlike"}); derr == nil {
		cerr.AddDetail(d)
	}
	return cerr
}
