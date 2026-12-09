package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"

	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/store"
)

const (
	MaxListsPerUser   = 20
	MaxListMembers    = 100
	MaxListNameLen    = 25
	MaxListDescLen    = 100
	MaxListMembersReq = 100 // ListListMembers 的 page_size 上限
)

var (
	// ErrListNotFound：列表不存在，或是別人的私人列表。
	ErrListNotFound = errors.New("list not found")
	// ErrNotListOwner：修改別人的公開列表。
	ErrNotListOwner = errors.New("not the owner of this list")
	ErrListLimit    = fmt.Errorf("list limit of %d reached", MaxListsPerUser)
	ErrListFull     = fmt.Errorf("list member limit of %d reached", MaxListMembers)
)

// List 是列表與其成員數。
type List struct {
	ID          int64
	OwnerID     int64
	Name        string
	Description string
	Private     bool
	MemberCount int32
	CreatedAt   time.Time
}

// ListUpdate 是要修改的欄位；nil 表示不變。
type ListUpdate struct {
	Name, Description *string
	Private           *bool
}

func listFromRow(r store.GetListRow) List {
	return List{ID: r.ID, OwnerID: r.OwnerID, Name: r.Name, Description: r.Description, Private: r.Private, MemberCount: r.MemberCount, CreatedAt: r.CreatedAt}
}

func normalizeListName(name string) (string, error) {
	v := strings.TrimSpace(name)
	if v == "" || utf8.RuneCountInString(v) > MaxListNameLen || strings.ContainsAny(v, "\r\n") {
		return "", fmt.Errorf("%w: list name must be 1-%d characters without line breaks", ErrInvalidArgument, MaxListNameLen)
	}
	return v, nil
}

func normalizeListDesc(desc string) (string, error) {
	v := strings.TrimSpace(desc)
	if utf8.RuneCountInString(v) > MaxListDescLen {
		return "", fmt.Errorf("%w: list description must be at most %d characters", ErrInvalidArgument, MaxListDescLen)
	}
	return v, nil
}

// CreateList 建立 ownerID 的列表。
func (s *Service) CreateList(ctx context.Context, ownerID int64, name, desc string, private bool) (List, error) {
	name, err := normalizeListName(name)
	if err != nil {
		return List{}, err
	}
	if desc, err = normalizeListDesc(desc); err != nil {
		return List{}, err
	}
	id, err := s.ids.Next()
	if err != nil {
		return List{}, fmt.Errorf("generate id: %w", err)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, ownerID); err != nil {
			return err
		}
		q := store.New(tx)
		// 同一使用者同時建立多個列表時依序檢查上限
		if err := q.LockPair(ctx, store.LockPairParams{A: ownerID, B: ownerID}); err != nil {
			return err
		}
		if n, err := q.CountOwnedLists(ctx, ownerID); err != nil {
			return fmt.Errorf("count lists: %w", err)
		} else if n >= MaxListsPerUser {
			return ErrListLimit
		}
		return q.InsertList(ctx, store.InsertListParams{ID: id, OwnerID: ownerID, Name: name, Description: desc, Private: private, CreatedAt: now})
	})
	if err != nil {
		return List{}, err
	}
	return List{ID: id, OwnerID: ownerID, Name: name, Description: desc, Private: private, CreatedAt: now}, nil
}

// GetList 回傳 viewer 看得到的列表（別人的私人列表視為不存在）。
func (s *Service) GetList(ctx context.Context, viewer, listID int64) (List, error) {
	r, err := store.New(s.pool).GetList(ctx, listID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && r.Private && r.OwnerID != viewer) {
		return List{}, ErrListNotFound
	}
	if err != nil {
		return List{}, fmt.Errorf("get list: %w", err)
	}
	return listFromRow(r), nil
}

// ownList 鎖住 viewer 自己的列表（修改用）。
func ownList(ctx context.Context, q *store.Queries, viewer, listID int64) (store.List, error) {
	l, err := q.LockList(ctx, listID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && l.Private && l.OwnerID != viewer) {
		return store.List{}, ErrListNotFound
	}
	if err != nil {
		return store.List{}, fmt.Errorf("lock list: %w", err)
	}
	if l.OwnerID != viewer {
		return store.List{}, ErrNotListOwner
	}
	return l, nil
}

// UpdateList 修改 viewer 自己的列表。
func (s *Service) UpdateList(ctx context.Context, viewer, listID int64, u ListUpdate) (List, error) {
	params := store.UpdateListParams{ID: listID}
	if u.Name != nil {
		v, err := normalizeListName(*u.Name)
		if err != nil {
			return List{}, err
		}
		params.Name = pgtype.Text{String: v, Valid: true}
	}
	if u.Description != nil {
		v, err := normalizeListDesc(*u.Description)
		if err != nil {
			return List{}, err
		}
		params.Description = pgtype.Text{String: v, Valid: true}
	}
	if u.Private != nil {
		params.Private = pgtype.Bool{Bool: *u.Private, Valid: true}
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		l, err := ownList(ctx, q, viewer, listID)
		if err != nil {
			return err
		}
		if err := q.UpdateList(ctx, params); err != nil {
			return err
		}
		if u.Private == nil || *u.Private == l.Private {
			return nil
		}
		return s.enqueue(ctx, tx, viewer, func(eventID int64) proto.Message {
			return &eventsv1.ListPrivacyChanged{EventId: eventID, ListId: listID, OwnerId: viewer, Private: *u.Private, CreateTime: timestamppb.New(now)}
		})
	})
	if err != nil {
		return List{}, err
	}
	return s.GetList(ctx, viewer, listID)
}

// DeleteList 刪除 viewer 自己的列表（成員一併刪除）。
func (s *Service) DeleteList(ctx context.Context, viewer, listID int64) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := ownList(ctx, q, viewer, listID); err != nil {
			return err
		}
		if err := q.DeleteList(ctx, listID); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, viewer, func(eventID int64) proto.Message {
			return &eventsv1.ListDeleted{EventId: eventID, ListId: listID, OwnerId: viewer, CreateTime: timestamppb.New(now)}
		})
	})
}

// ListsOf 回傳 userID 擁有的列表，最新在前；不是本人時略過私人列表。
func (s *Service) ListsOf(ctx context.Context, viewer, userID int64) ([]List, error) {
	rows, err := store.New(s.pool).ListsOfOwner(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list lists: %w", err)
	}
	out := make([]List, 0, len(rows))
	for _, r := range rows {
		if r.Private && viewer != userID {
			continue
		}
		out = append(out, listFromRow(store.GetListRow(r)))
	}
	return out, nil
}

// Membership 是 viewer 自己的一個列表，以及某位使用者是否在其中。
type Membership struct {
	List     List
	IsMember bool
}

// OwnListsFor 回傳 viewer 的所有列表，以及 userID 是否在各列表中。
func (s *Service) OwnListsFor(ctx context.Context, viewer, userID int64) ([]Membership, error) {
	lists, err := s.ListsOf(ctx, viewer, viewer)
	if err != nil {
		return nil, err
	}
	in, err := store.New(s.pool).ListsContaining(ctx, store.ListsContainingParams{OwnerID: viewer, UserID: userID})
	if err != nil {
		return nil, fmt.Errorf("lists containing: %w", err)
	}
	member := map[int64]bool{}
	for _, id := range in {
		member[id] = true
	}
	out := make([]Membership, len(lists))
	for i, l := range lists {
		out[i] = Membership{List: l, IsMember: member[l.ID]}
	}
	return out, nil
}

// AddListMember 把 userID 加入 viewer 自己的列表。已在列表中時不動作。
func (s *Service) AddListMember(ctx context.Context, viewer, listID, userID int64) error {
	id, err := s.ids.Next()
	if err != nil {
		return fmt.Errorf("generate id: %w", err)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, viewer); err != nil {
			return err
		}
		q := store.New(tx)
		l, err := ownList(ctx, q, viewer, listID)
		if err != nil {
			return err
		}
		if err := s.requireKnown(ctx, q, userID); err != nil {
			return err
		}
		if in, err := q.IsListMember(ctx, store.IsListMemberParams{ListID: listID, UserID: userID}); err != nil {
			return fmt.Errorf("check member: %w", err)
		} else if in {
			return nil
		}
		// 與封鎖互斥（Block 也取同一把鎖，並移除彼此列表中的成員）
		if userID != viewer {
			if err := q.LockPair(ctx, store.LockPairParams{A: viewer, B: userID}); err != nil {
				return err
			}
			if blocked, err := q.BlockedEitherWay(ctx, store.BlockedEitherWayParams{A: viewer, B: userID}); err != nil {
				return fmt.Errorf("check block: %w", err)
			} else if blocked {
				return ErrBlocked
			}
		}
		if n, err := q.CountListMembers(ctx, listID); err != nil {
			return fmt.Errorf("count members: %w", err)
		} else if n >= MaxListMembers {
			return ErrListFull
		}
		if err := q.InsertListMember(ctx, store.InsertListMemberParams{ListID: listID, UserID: userID, ID: id, CreatedAt: now}); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, viewer, func(eventID int64) proto.Message {
			return &eventsv1.ListMemberAdded{
				EventId: eventID, ListId: listID, OwnerId: viewer, UserId: userID, Private: l.Private, CreateTime: timestamppb.New(now),
			}
		})
	})
}

// RemoveListMember 從 viewer 自己的列表移除 userID。
func (s *Service) RemoveListMember(ctx context.Context, viewer, listID, userID int64) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := ownList(ctx, q, viewer, listID); err != nil {
			return err
		}
		n, err := q.DeleteListMember(ctx, store.DeleteListMemberParams{ListID: listID, UserID: userID})
		if err != nil || n == 0 {
			return err
		}
		return s.enqueue(ctx, tx, viewer, func(eventID int64) proto.Message {
			return &eventsv1.ListMemberRemoved{EventId: eventID, ListId: listID, OwnerId: viewer, UserId: userID, CreateTime: timestamppb.New(now)}
		})
	})
}

// MaxBatchGetLists 是 BatchGetLists 一次最多的 ID 數。
const MaxBatchGetLists = 100

// BatchGetLists 依 ID 取得列表（內部服務用：含私人列表），不存在的略過。
func (s *Service) BatchGetLists(ctx context.Context, ids []int64) ([]List, error) {
	if len(ids) > MaxBatchGetLists {
		return nil, fmt.Errorf("%w: at most %d list_ids", ErrInvalidArgument, MaxBatchGetLists)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := store.New(s.pool).BatchGetLists(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("batch get lists: %w", err)
	}
	out := make([]List, len(rows))
	for i, r := range rows {
		out[i] = listFromRow(store.GetListRow(r))
	}
	return out, nil
}

// ListMembers 列出 viewer 看得到的列表的成員，最近加入的在前。
func (s *Service) ListMembers(ctx context.Context, viewer, listID int64, pageSize int32, pageToken string) (Page, error) {
	if _, err := s.GetList(ctx, viewer, listID); err != nil {
		return Page{}, err
	}
	if pageSize > MaxListMembersReq {
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxListMembersReq)
	}
	return s.list(ctx, 0, false, pageSize, pageToken, func(q *store.Queries, before int64, limit int32) ([]int64, []int64, error) {
		rows, err := q.ListListMembers(ctx, store.ListListMembersParams{ListID: listID, BeforeID: before, MaxRows: limit})
		ids, cursors := make([]int64, len(rows)), make([]int64, len(rows))
		for i, r := range rows {
			ids[i], cursors[i] = r.UserID, r.ID
		}
		return ids, cursors, err
	})
}
