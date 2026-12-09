package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

// ErrProtected：受保護帳號的貼文，讀者不是作者本人也不是追蹤者；或是不能轉推、引用受保護帳號的貼文。
var ErrProtected = errors.New("protected account")

// errSuspended：作者已被停權。對單則貼文而言等同不存在（errors.Is ErrNotFound）；作者的列表則回傳空頁。
var errSuspended = fmt.Errorf("author suspended: %w", ErrNotFound)

// Graph 是 graph 服務中 tweet 用到的部分：確認讀者是否追蹤受保護的作者。
type Graph interface {
	GetRelationships(context.Context, *graphv1.GetRelationshipsRequest) (*graphv1.GetRelationshipsResponse, error)
}

// WithGraph 設定 graph client（未設定時，受保護帳號的貼文只有作者本人看得到）。
func (s *Service) WithGraph(g Graph) *Service {
	s.graph = g
	return s
}

// hiddenProtected 回傳 authors 當中 viewer 看不到的受保護帳號（viewer 為 0 表示未登入）。
// 只有作者在本地的受保護副本中時才向 graph 確認；graph 無法使用時當作沒有追蹤（寧可少顯示，不外洩）。
func (s *Service) hiddenProtected(ctx context.Context, q *store.Queries, viewer int64, authors []int64) (map[int64]bool, error) {
	var others []int64
	seen := map[int64]bool{}
	for _, a := range authors {
		if a != viewer && !seen[a] {
			seen[a] = true
			others = append(others, a)
		}
	}
	if len(others) == 0 {
		return nil, nil
	}
	protected, err := q.ProtectedAmong(ctx, others)
	if err != nil {
		return nil, fmt.Errorf("protected among: %w", err)
	}
	if len(protected) == 0 {
		return nil, nil
	}
	hidden := make(map[int64]bool, len(protected))
	for _, id := range protected {
		hidden[id] = true
	}
	if viewer == 0 || s.graph == nil {
		return hidden, nil
	}
	for start := 0; start < len(protected); start += maxRelationshipsReq {
		chunk := protected[start:min(start+maxRelationshipsReq, len(protected))]
		resp, err := s.graph.GetRelationships(authctx.WithUserID(ctx, viewer), &graphv1.GetRelationshipsRequest{UserIds: chunk})
		if err != nil {
			slog.WarnContext(ctx, "graph unavailable; hiding protected authors", "err", err)
			return hidden, nil
		}
		for _, r := range resp.GetRelationships() {
			if r.GetFollowing() {
				delete(hidden, r.GetUserId())
			}
		}
	}
	return hidden, nil
}

// maxRelationshipsReq 是 graph GetRelationships 一次最多的 ID 數。
const maxRelationshipsReq = 100

// checkCanSee：author 被停權時回傳 errSuspended；是受保護的帳號且 viewer 看不到時回傳 ErrProtected。
func (s *Service) checkCanSee(ctx context.Context, q *store.Queries, viewer, author int64) error {
	if sus, err := q.SuspendedAmong(ctx, []int64{author}); err != nil {
		return fmt.Errorf("suspended among: %w", err)
	} else if len(sus) > 0 {
		return errSuspended
	}
	hidden, err := s.hiddenProtected(ctx, q, viewer, []int64{author})
	if err != nil {
		return err
	}
	if hidden[author] {
		return ErrProtected
	}
	return nil
}

// checkAccess：與作者之間沒有封鎖關係，且看得到作者的貼文（按讚、書籤、回覆前）。
func (s *Service) checkAccess(ctx context.Context, q *store.Queries, user, author int64) error {
	if err := checkNotBlocked(ctx, q, user, author); err != nil {
		return err
	}
	return s.checkCanSee(ctx, q, user, author)
}

// checkShareable：可以轉推或引用（受保護帳號的貼文只有作者本人可以）。
func (s *Service) checkShareable(ctx context.Context, q *store.Queries, user, author int64) error {
	if err := checkNotBlocked(ctx, q, user, author); err != nil {
		return err
	}
	if user == author {
		return nil
	}
	protected, err := q.ProtectedAmong(ctx, []int64{author})
	if err != nil {
		return fmt.Errorf("protected among: %w", err)
	}
	if len(protected) > 0 {
		return ErrProtected
	}
	return nil
}

// checkTweetVisible：tweetID 存在時，其作者（轉推時為原文作者）必須看得到；不存在時不檢查（由呼叫端的列表自然為空）。
func (s *Service) checkTweetVisible(ctx context.Context, q *store.Queries, viewer, tweetID int64) error {
	t, err := resolveOriginal(ctx, q, tweetID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.checkCanSee(ctx, q, viewer, t.AuthorID)
}

// SetSuspended 維護 auth 停權帳號的副本（事件處理，冪等）。
func (s *Service) SetSuspended(ctx context.Context, userID int64, suspended bool) error {
	q := store.New(s.pool)
	if suspended {
		return q.InsertSuspended(ctx, userID)
	}
	return q.DeleteSuspended(ctx, userID)
}

// SetProtected 維護 graph 受保護帳號的副本（事件處理，冪等）。
func (s *Service) SetProtected(ctx context.Context, userID int64, protected bool) error {
	q := store.New(s.pool)
	if protected {
		return q.InsertProtected(ctx, userID)
	}
	return q.DeleteProtected(ctx, userID)
}
