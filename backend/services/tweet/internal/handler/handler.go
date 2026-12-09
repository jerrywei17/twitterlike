// Package handler 把 Connect RPC 轉接到 service 層，並負責錯誤碼與型別轉換。
package handler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/types/known/timestamppb"

	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

type Handler struct {
	svc *service.Service
}

var _ tweetv1connect.TweetServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// viewer 是目前使用者；未登入為 0（liked / retweeted 一律為 false）。
func viewer(ctx context.Context) int64 {
	id, _ := authctx.UserID(ctx)
	return id
}

func (h *Handler) CreateTweet(ctx context.Context, req *tweetv1.CreateTweetRequest) (*tweetv1.CreateTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	media := mediaInputs(req.GetMedia())
	d := service.Draft{Text: req.GetText(), InReplyTo: req.GetInReplyToTweetId(), QuoteOf: req.GetQuoteTweetId(), Media: media}
	if p := req.GetPoll(); p != nil {
		d.Poll = &service.PollInput{Options: p.GetOptions(), DurationMinutes: p.GetDurationMinutes()}
	}
	t, err := h.svc.Post(ctx, userID, d)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.CreateTweetResponse{Tweet: toProto(t)}, nil
}

func (h *Handler) GetTweet(ctx context.Context, req *tweetv1.GetTweetRequest) (*tweetv1.GetTweetResponse, error) {
	t, err := h.svc.Get(ctx, viewer(ctx), req.GetId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.GetTweetResponse{Tweet: toProto(t)}, nil
}

func (h *Handler) BatchGetTweets(ctx context.Context, req *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	ts, err := h.svc.BatchGet(ctx, viewer(ctx), req.GetIds())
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

// RemoveTweet 是內部服務用（gateway 不開放）。
func (h *Handler) RemoveTweet(ctx context.Context, req *tweetv1.RemoveTweetRequest) (*tweetv1.RemoveTweetResponse, error) {
	if err := h.svc.Remove(ctx, req.GetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.RemoveTweetResponse{}, nil
}

func (h *Handler) VotePoll(ctx context.Context, req *tweetv1.VotePollRequest) (*tweetv1.VotePollResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.Vote(ctx, userID, req.GetTweetId(), req.GetOption())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.VotePollResponse{Poll: pollProto(p, time.Now())}, nil
}

// pollProto 轉成 API 的投票；結果隱藏時各選項票數為 0。
func pollProto(p *service.Poll, now time.Time) *tweetv1.Poll {
	if p == nil {
		return nil
	}
	out := &tweetv1.Poll{
		EndTime: timestamppb.New(p.EndsAt), Closed: p.Closed(now), TotalVotes: p.Total(),
		VotedOption: int32(p.Voted), ResultsHidden: p.ResultsHidden,
	}
	for _, o := range p.Options {
		po := &tweetv1.PollOption{Label: o.Label}
		if !p.ResultsHidden {
			po.VoteCount = o.Votes
		}
		out.Options = append(out.Options, po)
	}
	return out
}

func (h *Handler) EditTweet(ctx context.Context, req *tweetv1.EditTweetRequest) (*tweetv1.EditTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	var media *[]service.MediaInput
	if req.GetMedia() != nil {
		in := mediaInputs(req.GetMedia().GetItems())
		media = &in
	}
	v, err := h.svc.EditTweet(ctx, userID, req.GetTweetId(), req.GetText(), media)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.EditTweetResponse{Tweet: toProto(v)}, nil
}

func (h *Handler) ListTweetEdits(ctx context.Context, req *tweetv1.ListTweetEditsRequest) (*tweetv1.ListTweetEditsResponse, error) {
	vs, err := h.svc.ListEdits(ctx, viewer(ctx), req.GetTweetId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*tweetv1.TweetVersion, len(vs))
	for i, v := range vs {
		out[i] = &tweetv1.TweetVersion{Text: v.Text, CreateTime: timestamppb.New(v.CreatedAt), Media: mediaProtos(v.Media)}
	}
	return &tweetv1.ListTweetEditsResponse{Versions: out}, nil
}

func (h *Handler) ListUserTweets(ctx context.Context, req *tweetv1.ListUserTweetsRequest) (*tweetv1.ListUserTweetsResponse, error) {
	p, err := h.svc.ListByAuthorFiltered(ctx, viewer(ctx), req.GetUserId(), service.AuthorFilter{IncludeReplies: req.GetIncludeReplies(), MediaOnly: req.GetMediaOnly()}, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	resp := &tweetv1.ListUserTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}
	if p.Pinned != nil {
		resp.PinnedTweet = toProto(*p.Pinned)
	}
	return resp, nil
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

func (h *Handler) ListReplies(ctx context.Context, req *tweetv1.ListRepliesRequest) (*tweetv1.ListRepliesResponse, error) {
	p, err := h.svc.ListReplies(ctx, viewer(ctx), req.GetTweetId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListRepliesResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) LikeTweet(ctx context.Context, req *tweetv1.LikeTweetRequest) (*tweetv1.LikeTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Like(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.LikeTweetResponse{}, nil
}

func (h *Handler) UnlikeTweet(ctx context.Context, req *tweetv1.UnlikeTweetRequest) (*tweetv1.UnlikeTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unlike(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.UnlikeTweetResponse{}, nil
}

func (h *Handler) Retweet(ctx context.Context, req *tweetv1.RetweetRequest) (*tweetv1.RetweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	t, err := h.svc.Retweet(ctx, userID, req.GetTweetId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.RetweetResponse{Tweet: toProto(t)}, nil
}

func (h *Handler) Unretweet(ctx context.Context, req *tweetv1.UnretweetRequest) (*tweetv1.UnretweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unretweet(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.UnretweetResponse{}, nil
}

func (h *Handler) ListLikedTweets(ctx context.Context, req *tweetv1.ListLikedTweetsRequest) (*tweetv1.ListLikedTweetsResponse, error) {
	p, err := h.svc.ListLiked(ctx, viewer(ctx), req.GetUserId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListLikedTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListLikingUsers(ctx context.Context, req *tweetv1.ListLikingUsersRequest) (*tweetv1.ListLikingUsersResponse, error) {
	p, err := h.svc.ListLikingUsers(ctx, viewer(ctx), req.GetTweetId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListLikingUsersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListRetweetingUsers(ctx context.Context, req *tweetv1.ListRetweetingUsersRequest) (*tweetv1.ListRetweetingUsersResponse, error) {
	p, err := h.svc.ListRetweetingUsers(ctx, viewer(ctx), req.GetTweetId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListRetweetingUsersResponse{UserIds: p.UserIDs, NextPageToken: p.NextPageToken}, nil
}

func toProtos(ts []service.View) []*tweetv1.Tweet {
	out := make([]*tweetv1.Tweet, len(ts))
	for i, t := range ts {
		out[i] = toProto(t)
	}
	return out
}

func toProto(v service.View) *tweetv1.Tweet {
	t := &tweetv1.Tweet{
		Id:               v.ID,
		AuthorId:         v.AuthorID,
		Text:             v.Text,
		CreateTime:       timestamppb.New(v.CreatedAt),
		InReplyToTweetId: v.InReplyToTweetID,
		InReplyToUserId:  v.InReplyToUserID,
		ConversationId:   v.ConversationID,
		ReplyCount:       v.ReplyCount,
		RetweetOfTweetId: v.RetweetOfTweetID,
		RetweetOfUserId:  v.RetweetOfUserID,
		LikeCount:        v.LikeCount,
		RetweetCount:     v.RetweetCount,
		QuotedTweetId:    v.QuotedTweetID,
		QuoteCount:       v.QuoteCount,
		Liked:            v.Liked,
		Retweeted:        v.Retweeted,
		Bookmarked:       v.Bookmarked,
		Pinned:           v.Pinned,
		EditCount:        int32(v.EditCount),
	}
	if v.EditedAt.Valid {
		t.EditTime = timestamppb.New(v.EditedAt.Time)
	}
	t.Poll = pollProto(v.Poll, time.Now())
	if until := service.EditableUntil(v.Tweet); !until.IsZero() {
		t.EditableUntil = timestamppb.New(until)
	}
	for _, m := range v.Mentions() {
		t.Mentions = append(t.Mentions, &tweetv1.Mention{UserId: m.UserID, Start: m.Start, End: m.End})
	}
	for _, h := range v.Hashtags() {
		t.Hashtags = append(t.Hashtags, &tweetv1.Hashtag{Tag: h.Tag, Start: h.Start, End: h.End})
	}
	t.Media = mediaProtos(v.Media)
	if v.Original != nil {
		t.RetweetedTweet = toProto(*v.Original)
	}
	if v.Quoted != nil {
		t.QuotedTweet = toProto(*v.Quoted)
	}
	return t
}

func toConnectError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrMediaNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrMediaNotUsable):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrPermissionDenied):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, service.ErrBlocked):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, service.ErrProtected):
		return withReason(connect.CodePermissionDenied, err, "PROTECTED")
	case errors.Is(err, service.ErrEditWindowClosed):
		return withReason(connect.CodeFailedPrecondition, err, "EDIT_WINDOW_CLOSED")
	case errors.Is(err, service.ErrEditLimit):
		return withReason(connect.CodeFailedPrecondition, err, "EDIT_LIMIT_REACHED")
	case errors.Is(err, service.ErrPollClosed):
		return withReason(connect.CodeFailedPrecondition, err, "POLL_CLOSED")
	case errors.Is(err, service.ErrAlreadyVoted):
		return withReason(connect.CodeFailedPrecondition, err, "ALREADY_VOTED")
	case errors.Is(err, service.ErrUpstream):
		slog.WarnContext(ctx, "upstream error", "err", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("temporarily unavailable, please retry"))
	case errors.Is(err, service.ErrUserDeleted):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("account has been deleted"))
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

func (h *Handler) SearchTweets(ctx context.Context, req *tweetv1.SearchTweetsRequest) (*tweetv1.SearchTweetsResponse, error) {
	p, err := h.svc.Search(ctx, viewer(ctx), req.GetQuery(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.SearchTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) ListTrendingHashtags(ctx context.Context, req *tweetv1.ListTrendingHashtagsRequest) (*tweetv1.ListTrendingHashtagsResponse, error) {
	items, err := h.svc.Trending(ctx, req.GetLimit())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*tweetv1.TrendingHashtag, len(items))
	for i, t := range items {
		out[i] = &tweetv1.TrendingHashtag{Tag: t.Tag, TweetCount: t.TweetCount, UserCount: t.UserCount}
	}
	return &tweetv1.ListTrendingHashtagsResponse{Hashtags: out}, nil
}

func (h *Handler) ListQuoteTweets(ctx context.Context, req *tweetv1.ListQuoteTweetsRequest) (*tweetv1.ListQuoteTweetsResponse, error) {
	p, err := h.svc.ListQuotes(ctx, viewer(ctx), req.GetTweetId(), req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListQuoteTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) BookmarkTweet(ctx context.Context, req *tweetv1.BookmarkTweetRequest) (*tweetv1.BookmarkTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Bookmark(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.BookmarkTweetResponse{}, nil
}

func (h *Handler) UnbookmarkTweet(ctx context.Context, req *tweetv1.UnbookmarkTweetRequest) (*tweetv1.UnbookmarkTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unbookmark(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.UnbookmarkTweetResponse{}, nil
}

func (h *Handler) ListBookmarkedTweets(ctx context.Context, req *tweetv1.ListBookmarkedTweetsRequest) (*tweetv1.ListBookmarkedTweetsResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.ListBookmarked(ctx, userID, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.ListBookmarkedTweetsResponse{Tweets: toProtos(p.Tweets), NextPageToken: p.NextPageToken}, nil
}

func (h *Handler) PinTweet(ctx context.Context, req *tweetv1.PinTweetRequest) (*tweetv1.PinTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Pin(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.PinTweetResponse{}, nil
}

func (h *Handler) UnpinTweet(ctx context.Context, req *tweetv1.UnpinTweetRequest) (*tweetv1.UnpinTweetResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.Unpin(ctx, userID, req.GetTweetId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &tweetv1.UnpinTweetResponse{}, nil
}

// withReason 附上 google.rpc.ErrorInfo（domain twitterlike），讓客戶端依 reason 顯示訊息。
func withReason(code connect.Code, err error, reason string) error {
	cerr := connect.NewError(code, err)
	if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{Reason: reason, Domain: "twitterlike"}); derr == nil {
		cerr.AddDetail(d)
	}
	return cerr
}

func mediaProtos(media []store.TweetMedia) []*tweetv1.MediaAttachment {
	var out []*tweetv1.MediaAttachment
	for _, m := range media {
		out = append(out, &tweetv1.MediaAttachment{
			MediaId: m.MediaID, Url: m.Url, Width: m.Width, Height: m.Height, AltText: m.AltText,
			Type: tweetv1.MediaType(m.Kind), PosterUrl: m.PosterUrl, DurationMs: m.DurationMs,
		})
	}
	return out
}

func mediaInputs(in []*tweetv1.MediaInput) []service.MediaInput {
	out := make([]service.MediaInput, len(in))
	for i, m := range in {
		out[i] = service.MediaInput{MediaID: m.GetMediaId(), AltText: m.GetAltText()}
	}
	return out
}
