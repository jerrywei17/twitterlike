package service

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/store"
)

const (
	DefaultSuggestionLimit = 10
	MaxSuggestionLimit     = 30
	// MaxSuggestionDismissals 是每人保留的略過筆數；更早略過的可能再次被推薦。
	MaxSuggestionDismissals = 1000
)

// SuggestionReason 對應 graph.v1.SuggestionReason。
type SuggestionReason int32

const (
	ReasonFollowedByFollowing SuggestionReason = 1
	ReasonFollowsYou          SuggestionReason = 2
	ReasonPopular             SuggestionReason = 3
)

type Suggestion struct {
	UserID          int64
	Reason          SuggestionReason
	FollowedByCount int32
	FollowedBy      []int64
}

// Suggest 推薦 userID 追蹤的人：你追蹤的人也在追蹤的 → 追蹤你但還沒回追的 → 熱門帳號，去重後最多 limit 位。
func (s *Service) Suggest(ctx context.Context, userID int64, limit int32) ([]Suggestion, error) {
	switch {
	case limit == 0:
		limit = DefaultSuggestionLimit
	case limit < 0 || limit > MaxSuggestionLimit:
		return nil, fmt.Errorf("%w: limit must be 1-%d", ErrInvalidArgument, MaxSuggestionLimit)
	}
	q := store.New(s.pool)
	out := make([]Suggestion, 0, limit)
	seen := map[int64]bool{}
	add := func(sg Suggestion) bool {
		if !seen[sg.UserID] {
			seen[sg.UserID] = true
			out = append(out, sg)
		}
		return len(out) >= int(limit)
	}

	mutual, err := q.SuggestFollowedByFollowing(ctx, store.SuggestFollowedByFollowingParams{UserID: userID, MaxRows: limit})
	if err != nil {
		return nil, fmt.Errorf("suggest followed by following: %w", err)
	}
	for _, r := range mutual {
		if add(Suggestion{UserID: r.UserID, Reason: ReasonFollowedByFollowing, FollowedByCount: r.FollowedByCount, FollowedBy: r.FollowedBy}) {
			return out, nil
		}
	}
	// 之後的來源可能與前面重複：多取 limit 筆
	followers, err := q.SuggestFollowers(ctx, store.SuggestFollowersParams{UserID: userID, MaxRows: limit * 2})
	if err != nil {
		return nil, fmt.Errorf("suggest followers: %w", err)
	}
	for _, id := range followers {
		if add(Suggestion{UserID: id, Reason: ReasonFollowsYou}) {
			return out, nil
		}
	}
	popular, err := q.SuggestPopular(ctx, store.SuggestPopularParams{UserID: userID, MaxRows: limit * 3})
	if err != nil {
		return nil, fmt.Errorf("suggest popular: %w", err)
	}
	for _, id := range popular {
		if add(Suggestion{UserID: id, Reason: ReasonPopular}) {
			return out, nil
		}
	}
	return out, nil
}

// DismissSuggestion 讓 target 不再出現在 userID 的推薦中。已略過時更新為最近略過的。
func (s *Service) DismissSuggestion(ctx context.Context, userID, target int64) error {
	if userID == target {
		return fmt.Errorf("%w: cannot dismiss yourself", ErrInvalidArgument)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q, err := s.beginRelation(ctx, tx, userID, target)
		if err != nil {
			return err
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if err := q.UpsertSuggestionDismissal(ctx, store.UpsertSuggestionDismissalParams{
			DismisserID: userID, DismissedID: target, ID: id, CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("insert suggestion dismissal: %w", err)
		}
		if err := q.PruneSuggestionDismissals(ctx, store.PruneSuggestionDismissalsParams{
			UserID: userID, Skip: MaxSuggestionDismissals - 1,
		}); err != nil {
			return fmt.Errorf("prune suggestion dismissals: %w", err)
		}
		return nil
	})
}
