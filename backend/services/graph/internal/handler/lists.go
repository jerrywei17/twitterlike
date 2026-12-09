package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	listv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/service"
)

// Lists 實作 ListService。
type Lists struct {
	svc *service.Service
}

var _ listv1connect.ListServiceHandler = (*Lists)(nil)

func NewLists(svc *service.Service) *Lists { return &Lists{svc: svc} }

func listProto(l service.List) *listv1.List {
	return &listv1.List{
		Id: l.ID, OwnerId: l.OwnerID, Name: l.Name, Description: l.Description, Private: l.Private,
		MemberCount: l.MemberCount, CreateTime: timestamppb.New(l.CreatedAt),
	}
}

func (h *Lists) CreateList(ctx context.Context, req *listv1.CreateListRequest) (*listv1.CreateListResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	l, err := h.svc.CreateList(ctx, uid, req.GetName(), req.GetDescription(), req.GetPrivate())
	if err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.CreateListResponse{List: listProto(l)}, nil
}

func (h *Lists) UpdateList(ctx context.Context, req *listv1.UpdateListRequest) (*listv1.UpdateListResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	l, err := h.svc.UpdateList(ctx, uid, req.GetListId(), service.ListUpdate{Name: req.Name, Description: req.Description, Private: req.Private})
	if err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.UpdateListResponse{List: listProto(l)}, nil
}

func (h *Lists) DeleteList(ctx context.Context, req *listv1.DeleteListRequest) (*listv1.DeleteListResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.DeleteList(ctx, uid, req.GetListId()); err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.DeleteListResponse{}, nil
}

func (h *Lists) GetList(ctx context.Context, req *listv1.GetListRequest) (*listv1.GetListResponse, error) {
	l, err := h.svc.GetList(ctx, viewerID(ctx), req.GetListId())
	if err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.GetListResponse{List: listProto(l)}, nil
}

func (h *Lists) ListUserLists(ctx context.Context, req *listv1.ListUserListsRequest) (*listv1.ListUserListsResponse, error) {
	ls, err := h.svc.ListsOf(ctx, viewerID(ctx), req.GetUserId())
	if err != nil {
		return nil, listError(ctx, err)
	}
	out := make([]*listv1.List, len(ls))
	for i, l := range ls {
		out[i] = listProto(l)
	}
	return &listv1.ListUserListsResponse{Lists: out}, nil
}

func (h *Lists) ListOwnListsForUser(ctx context.Context, req *listv1.ListOwnListsForUserRequest) (*listv1.ListOwnListsForUserResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := h.svc.OwnListsFor(ctx, uid, req.GetUserId())
	if err != nil {
		return nil, listError(ctx, err)
	}
	out := make([]*listv1.ListMembership, len(ms))
	for i, m := range ms {
		out[i] = &listv1.ListMembership{List: listProto(m.List), IsMember: m.IsMember}
	}
	return &listv1.ListOwnListsForUserResponse{Lists: out}, nil
}

func (h *Lists) AddListMember(ctx context.Context, req *listv1.AddListMemberRequest) (*listv1.AddListMemberResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.AddListMember(ctx, uid, req.GetListId(), req.GetUserId()); err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.AddListMemberResponse{}, nil
}

func (h *Lists) RemoveListMember(ctx context.Context, req *listv1.RemoveListMemberRequest) (*listv1.RemoveListMemberResponse, error) {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.RemoveListMember(ctx, uid, req.GetListId(), req.GetUserId()); err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.RemoveListMemberResponse{}, nil
}

func (h *Lists) ListListMembers(ctx context.Context, req *listv1.ListListMembersRequest) (*listv1.ListListMembersResponse, error) {
	p, err := h.svc.ListMembers(ctx, viewerID(ctx), req.GetListId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, listError(ctx, err)
	}
	return &listv1.ListListMembersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

// viewerID 是目前使用者；未登入時為 0。
func viewerID(ctx context.Context) int64 {
	id, _ := authctx.UserID(ctx)
	return id
}

func listError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrListNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrNotListOwner):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, service.ErrListLimit):
		return withReason(connect.CodeFailedPrecondition, err, "LIST_LIMIT_REACHED")
	case errors.Is(err, service.ErrListFull):
		return withReason(connect.CodeFailedPrecondition, err, "LIST_FULL")
	default:
		return toConnectError(ctx, err)
	}
}

func (h *Lists) BatchGetLists(ctx context.Context, req *listv1.BatchGetListsRequest) (*listv1.BatchGetListsResponse, error) {
	ls, err := h.svc.BatchGetLists(ctx, req.GetListIds())
	if err != nil {
		return nil, listError(ctx, err)
	}
	resp := &listv1.BatchGetListsResponse{Lists: make([]*listv1.List, len(ls))}
	for i, l := range ls {
		resp.Lists[i] = listProto(l)
	}
	return resp, nil
}
