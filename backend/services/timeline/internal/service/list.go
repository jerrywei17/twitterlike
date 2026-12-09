package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"connectrpc.com/connect"

	listv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

// ErrListNotFound：列表不存在或讀者看不到（別人的私人列表）。
var ErrListNotFound = errors.New("list not found")

// Lists 是 timeline 用到的 ListService 方法（以讀者身分呼叫：私人列表只有擁有者看得到）。
type Lists interface {
	ListListMembers(context.Context, *listv1.ListListMembersRequest) (*listv1.ListListMembersResponse, error)
}

// WithLists 設定 ListService client（列表 timeline）。
func (s *Service) WithLists(l Lists) *Service {
	s.lists = l
	return s
}

// maxListMembers 與 graph 的列表成員上限一致：一次取得全部成員。
const maxListMembers = 100

// ListTimeline 回傳列表成員的貼文與轉推（不含回覆），最新在前：合併各成員的近期貼文（Redis），不另外推送。
func (s *Service) ListTimeline(ctx context.Context, viewer, listID int64, pageSize int32, pageToken string) (Page, error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	var before int64
	if pageToken != "" {
		var err error
		if before, err = decodePageToken(pageToken); err != nil {
			return Page{}, err
		}
	}
	members, err := s.listMembers(ctx, listID)
	if err != nil {
		return Page{}, err
	}
	if len(members) == 0 {
		return Page{}, nil
	}
	keys := make([]string, len(members))
	for i, id := range members {
		keys[i] = store.UserKey(id)
	}
	// 沒有完整標記的成員（Redis 遺失資料、或從沒被讀取過）先從 tweet 服務重建；失敗時用現有內容回應。
	if done, err := s.store.Complete(ctx, keys...); err != nil {
		slog.WarnContext(ctx, "check list completeness failed", "err", err)
	} else {
		var missing []int64
		for i, ok := range done {
			if !ok {
				missing = append(missing, members[i])
			}
		}
		if err := s.rebuild.UserLists(ctx, missing); err != nil {
			slog.WarnContext(ctx, "rebuild recent tweets failed", "err", err)
		}
	}
	ids, err := s.store.Page(ctx, keys, before, int64(pageSize)+1)
	if err != nil {
		return Page{}, fmt.Errorf("%w: redis: %w", ErrUpstream, err)
	}
	var next string
	if len(ids) > int(pageSize) {
		ids = ids[:pageSize]
		next = encodePageToken(ids[len(ids)-1])
	}
	items, err := s.hydrate(ctx, viewer, ids)
	if err != nil {
		return Page{}, err
	}
	return Page{Items: items, NextPageToken: next}, nil
}

// listMembers 以讀者身分（ctx）取得列表的所有成員；看不到列表時回傳 ErrListNotFound。
func (s *Service) listMembers(ctx context.Context, listID int64) ([]int64, error) {
	if s.lists == nil {
		return nil, fmt.Errorf("%w: list service not configured", ErrUpstream)
	}
	mr, err := s.lists.ListListMembers(ctx, &listv1.ListListMembersRequest{ListId: listID, PageSize: maxListMembers})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, ErrListNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: list members: %w", ErrUpstream, err)
	}
	return mr.GetUserIds(), nil
}
