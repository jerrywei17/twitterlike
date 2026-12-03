package service

import (
	"context"
	"fmt"

	"github.com/twitterlike/backend/services/graph/internal/store"
)

const (
	DefaultSuggestionLimit = 10
	MaxSuggestionLimit     = 30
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
