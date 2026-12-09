package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/services/graph/internal/store"
)

func TestSuggest(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4, 5, 6, 7, 8, 9)
	follow := func(pairs ...[2]int64) {
		t.Helper()
		for _, p := range pairs {
			if err := svc.Follow(ctx, p[0], p[1]); err != nil {
				t.Fatalf("follow %v: %v", p, err)
			}
		}
	}
	// 1 追蹤 2、3（3 較新）；2 追蹤 4、5、1（自己不推薦）；3 追蹤 4、6、2（已追蹤不推薦）
	follow([2]int64{1, 2}, [2]int64{1, 3},
		[2]int64{2, 4}, [2]int64{2, 5}, [2]int64{2, 1},
		[2]int64{3, 4}, [2]int64{3, 6}, [2]int64{3, 2},
		[2]int64{7, 1},                                 // 7 追蹤 1：追蹤你
		[2]int64{9, 8}, [2]int64{7, 8}, [2]int64{6, 8}) // 8 是熱門帳號
	if err := svc.Block(ctx, 1, 5); err != nil { // 封鎖的人不推薦
		t.Fatal(err)
	}

	type row struct {
		id     int64
		reason SuggestionReason
		count  int32
		by     []int64
	}
	get := func(limit int32) []row {
		t.Helper()
		sgs, err := svc.Suggest(ctx, 1, limit)
		if err != nil {
			t.Fatal(err)
		}
		var out []row
		for _, s := range sgs {
			out = append(out, row{s.UserID, s.Reason, s.FollowedByCount, s.FollowedBy})
		}
		return out
	}
	want := []row{
		{4, ReasonFollowedByFollowing, 2, []int64{3, 2}},
		{6, ReasonFollowedByFollowing, 1, []int64{3}},
		{7, ReasonFollowsYou, 0, nil},
		{8, ReasonPopular, 0, nil},
	}
	eq := func(a, b row) bool {
		return a.id == b.id && a.reason == b.reason && a.count == b.count && slices.Equal(a.by, b.by)
	}
	if got := get(0); !slices.EqualFunc(got, want, eq) {
		t.Errorf("suggest = %+v\nwant %+v", got, want)
	}
	if got := get(2); !slices.EqualFunc(got, want[:2], eq) {
		t.Errorf("limit 2 = %+v", got)
	}

	// 靜音、被封鎖都排除；追蹤之後不再推薦
	if err := svc.Mute(ctx, 1, 7); err != nil {
		t.Fatal(err)
	}
	if err := svc.Block(ctx, 6, 1); err != nil {
		t.Fatal(err)
	}
	follow([2]int64{1, 8})
	var ids []int64
	for _, r := range get(0) {
		ids = append(ids, r.id)
	}
	if !slices.Equal(ids, []int64{4}) {
		t.Errorf("after mute/block/follow = %v, want [4]", ids)
	}

	if _, err := svc.Suggest(ctx, 1, MaxSuggestionLimit+1); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("limit too large: err = %v", err)
	}
}

func TestDismissSuggestion(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4, 5, 6)
	for _, p := range [][2]int64{{1, 2}, {2, 3}, {4, 1}, {6, 5}} {
		if err := svc.Follow(ctx, p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []int64 {
		t.Helper()
		sgs, err := svc.Suggest(ctx, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, s := range sgs {
			out = append(out, s.UserID)
		}
		return out
	}
	// 3：追蹤的人也在追蹤；4：追蹤你；5：熱門
	if got := ids(); !slices.Equal(got, []int64{3, 4, 5}) {
		t.Fatalf("before dismiss = %v", got)
	}
	// 三種來源都排除；重複略過視為成功
	for _, u := range []int64{3, 4, 5, 5} {
		if err := svc.DismissSuggestion(ctx, 1, u); err != nil {
			t.Fatalf("dismiss %d: %v", u, err)
		}
	}
	if got := ids(); len(got) != 0 {
		t.Errorf("after dismiss = %v, want none", got)
	}
	// 只影響略過的人自己的推薦
	if sgs, err := svc.Suggest(ctx, 6, 0); err != nil || len(sgs) == 0 {
		t.Errorf("other user's suggestions = %v, %v", sgs, err)
	}

	if err := svc.DismissSuggestion(ctx, 1, 1); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("dismiss self: err = %v", err)
	}
	if err := svc.DismissSuggestion(ctx, 1, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("dismiss unknown: err = %v", err)
	}

	// 只保留最近略過的：保留 2 筆時最早略過的 3 再次被推薦（5 重新略過過，算較新的）
	if err := store.New(svc.pool).PruneSuggestionDismissals(ctx, store.PruneSuggestionDismissalsParams{UserID: 1, Skip: 1}); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []int64{3}) {
		t.Errorf("after prune = %v, want [3]", got)
	}

	// 刪除帳號時一併清除（略過者與被略過者）
	for _, u := range []int64{4, 5} {
		if err := pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error { return svc.DeleteUser(ctx, tx, u) }); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := svc.pool.QueryRow(ctx, `SELECT count(*) FROM suggestion_dismissals`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("dismissals after delete = %d, want 0", n)
	}
}
