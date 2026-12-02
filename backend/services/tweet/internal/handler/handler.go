// Package handler 把 Connect RPC 轉接到 service 層，並負責錯誤碼與型別轉換。
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	tweetv1 "github.com/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/twitterlike/backend/libs/authctx"
	"github.com/twitterlike/backend/services/tweet/internal/service"
	"github.com/twitterlike/backend/services/tweet/internal/store"
)

type Handler struct {
	svc *service.Service
}

var _ tweetv1connect.TweetServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) CreateTweet(ctx context.Context, req *tweetv1.CreateTweetRequest) (*tweetv1.CreateTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	t, err := h.svc.Create(ctx, userID, req.GetText(), req.GetInReplyToTweetId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.CreateTweetResponse{Tweet: toProto(t)}, nil
}

func (h *Handler) GetTweet(ctx context.Context, req *tweetv1.GetTweetRequest) (*tweetv1.GetTweetResponse, error) {
	t, err := h.svc.Get(ctx, req.GetId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.GetTweetResponse{Tweet: toProto(t)}, nil
}

func (h *Handler) BatchGetTweets(ctx context.Context, req *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	ts, err := h.svc.BatchGet(ctx, req.GetIds())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.BatchGetTweetsResponse{Tweets: toProtos(ts)}, nil
}

func (h *Handler) DeleteTweet(ctx context.Context, req *tweetv1.DeleteTweetRequest) (*tweetv1.DeleteTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Delete(ctx, userID, req.GetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.DeleteTweetResponse{}, nil
}

func (h *Handler) ListUserTweets(ctx context.Context, req *tweetv1.ListUserTweetsRequest) (*tweetv1.ListUserTweetsResponse, error) {
	p, err := h.svc.ListByAuthor(ctx, req.GetUserId(), req.GetIncludeReplies(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListUserTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListReplies(ctx context.Context, req *tweetv1.ListRepliesRequest) (*tweetv1.ListRepliesResponse, error) {
	p, err := h.svc.ListReplies(ctx, req.GetTweetId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListRepliesResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) BatchListRecentTweetIds(ctx context.Context, req *tweetv1.BatchListRecentTweetIdsRequest) (*tweetv1.BatchListRecentTweetIdsResponse, error) {
	m, err := h.svc.RecentIDsByAuthors(ctx, req.GetUserIds(), req.GetLimitPerUser())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &tweetv1.BatchListRecentTweetIdsResponse{}
	for _, uid := range req.GetUserIds() { // 依 request 順序；重複的只回一次
		if ids, ok := m[uid]; ok {
			resp.Users = append(resp.Users, &tweetv1.UserTweetIds{UserId: uid, TweetIds: ids})
			delete(m, uid)
		}
	}
	return resp, nil
}

func toProtos(ts []store.Tweet) []*tweetv1.Tweet {
	out := make([]*tweetv1.Tweet, len(ts))
	for i, t := range ts {
		out[i] = toProto(t)
	}
	return out
}

func toProto(t store.Tweet) *tweetv1.Tweet {
	return &tweetv1.Tweet{
		Id:               t.ID,
		AuthorId:         t.AuthorID,
		Text:             t.Text,
		CreateTime:       timestamppb.New(t.CreatedAt),
		InReplyToTweetId: t.InReplyToTweetID,
		InReplyToUserId:  t.InReplyToUserID,
		ConversationId:   t.ConversationID,
		ReplyCount:       t.ReplyCount,
	}
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrPermissionDenied):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		// 不把內部錯誤細節回傳給呼叫者。
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
