// Package handler 把 ModerationService 的 RPC 對應到 service。
// 管理者權限由 gateway 檢查（policy.Admin）；本服務只接受來自 gateway 的請求。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/types/known/timestamppb"

	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1/moderationv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/service"
)

type Handler struct{ svc *service.Service }

var _ moderationv1connect.ModerationServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) ReportTweet(ctx context.Context, req *modv1.ReportTweetRequest) (*modv1.ReportTweetResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.ReportTweet(ctx, uid, req.GetTweetId(), req.GetReason(), req.GetComment()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &modv1.ReportTweetResponse{}, nil
}

func (h *Handler) ReportUser(ctx context.Context, req *modv1.ReportUserRequest) (*modv1.ReportUserResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.ReportUser(ctx, uid, req.GetUserId(), req.GetReason(), req.GetComment()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &modv1.ReportUserResponse{}, nil
}

func (h *Handler) ReportDirectMessage(ctx context.Context, req *modv1.ReportDirectMessageRequest) (*modv1.ReportDirectMessageResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if (req.GetPeerUserId() == 0) == (req.GetGroupId() == 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("exactly one of peer_user_id and group_id is required"))
	}
	if req.GetGroupId() != 0 {
		err = h.svc.ReportGroupMessage(ctx, uid, req.GetGroupId(), req.GetMessageId(), req.GetReason(), req.GetComment())
	} else {
		err = h.svc.ReportDirectMessage(ctx, uid, req.GetPeerUserId(), req.GetMessageId(), req.GetReason(), req.GetComment())
	}
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &modv1.ReportDirectMessageResponse{}, nil
}

func (h *Handler) ListReportCases(ctx context.Context, req *modv1.ListReportCasesRequest) (*modv1.ListReportCasesResponse, error) {
	if _, err := authctx.RequireUserID(ctx); err != nil {
		return nil, err
	}
	p, err := h.svc.ListCases(ctx, req.GetStatus(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := &modv1.ListReportCasesResponse{NextPageToken: p.Next}
	for _, c := range p.Cases {
		out.Cases = append(out.Cases, caseProto(c))
	}
	return out, nil
}

func (h *Handler) ResolveReportCase(ctx context.Context, req *modv1.ResolveReportCaseRequest) (*modv1.ResolveReportCaseResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.svc.Resolve(ctx, uid, req.GetCaseId(), req.GetAction())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &modv1.ResolveReportCaseResponse{Case: caseProto(c)}, nil
}

func (h *Handler) UnsuspendUser(ctx context.Context, req *modv1.UnsuspendUserRequest) (*modv1.UnsuspendUserResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unsuspend(ctx, uid, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &modv1.UnsuspendUserResponse{}, nil
}

func (h *Handler) ListModerationActions(ctx context.Context, req *modv1.ListModerationActionsRequest) (*modv1.ListModerationActionsResponse, error) {
	if _, err := authctx.RequireUserID(ctx); err != nil {
		return nil, err
	}
	p, err := h.svc.ListActions(ctx, req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := &modv1.ListModerationActionsResponse{NextPageToken: p.Next}
	for _, a := range p.Actions {
		out.Actions = append(out.Actions, &modv1.ModerationActionRecord{
			Id: a.ID, AdminId: a.AdminID, Action: modv1.ModerationAction(a.Action), UserId: a.UserID,
			TweetId: a.TweetID, CaseId: a.CaseID, TweetText: a.TweetText, CreateTime: timestamppb.New(a.CreatedAt),
			DirectMessageId: a.DmMessageID, DirectMessageText: a.MessageText,
		})
	}
	return out, nil
}

func caseProto(c service.Case) *modv1.ReportCase {
	out := &modv1.ReportCase{
		Id:             c.ID,
		TweetId:        c.TweetID,
		UserId:         c.UserID,
		TweetText:      c.TweetText,
		ReportCount:    c.ReportCount,
		LastReportTime: timestamppb.New(c.LastReportAt),
		Status:         modv1.CaseStatus(c.Status),
		Action:         modv1.ModerationAction(c.Action),
		ResolvedBy:     c.ResolvedBy,

		DirectMessageId:         c.DmMessageID,
		DirectMessageText:       c.MessageText,
		DirectMessageImageCount: c.MessageImageCount,
	}
	if c.ResolvedAt.Valid {
		out.ResolveTime = timestamppb.New(c.ResolvedAt.Time)
	}
	for _, r := range c.Recent {
		out.RecentReports = append(out.RecentReports, &modv1.Report{
			ReporterId: r.ReporterID, Reason: modv1.ReportReason(r.Reason), Comment: r.Comment, CreateTime: timestamppb.New(r.CreatedAt),
		})
	}
	return out
}

func withReason(code connect.Code, err error, reason string) error {
	cerr := connect.NewError(code, err)
	if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{Reason: reason, Domain: "twitterlike"}); derr == nil {
		cerr.AddDetail(d)
	}
	return cerr
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrCaseResolved):
		return withReason(connect.CodeFailedPrecondition, err, "CASE_RESOLVED")
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("upstream unavailable"))
	}
	slog.ErrorContext(ctx, "internal error", "err", err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}
