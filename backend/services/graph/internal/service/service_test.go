package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/graph/migrations"
)

func setup(t *testing.T, users ...int64) (*Service, context.Context) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()
	for _, u := range users {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return svc.RegisterUser(ctx, tx, u) }); err != nil {
			t.Fatal(err)
		}
	}
	return svc, ctx
}

func counts(t *testing.T, svc *Service, u int64) Counts {
	t.Helper()
	c, err := svc.GetCounts(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func events(t *testing.T, svc *Service) []string {
	t.Helper()
	rows, _ := svc.pool.Query(context.Background(), `SELECT event_type FROM outbox ORDER BY id`)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFollowUnfollow(t *testing.T) {
	svc, ctx := setup(t, 1, 2)

	if err := svc.Follow(ctx, 1, 1); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("follow self: err = %v", err)
	}
	if err := svc.Follow(ctx, 1, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("follow unknown: err = %v", err)
	}

	for range 2 { // 第二次為冪等
		if err := svc.Follow(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	if c := counts(t, svc, 1); c != (Counts{Following: 1}) {
		t.Errorf("counts(1) = %+v", c)
	}
	if c := counts(t, svc, 2); c != (Counts{Followers: 1}) {
		t.Errorf("counts(2) = %+v", c)
	}

	for range 2 {
		if err := svc.Unfollow(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	if c := counts(t, svc, 1); c != (Counts{}) {
		t.Errorf("counts(1) after unfollow = %+v", c)
	}
	if c := counts(t, svc, 2); c != (Counts{}) {
		t.Errorf("counts(2) after unfollow = %+v", c)
	}
	got := events(t, svc)
	want := []string{"twitterlike.events.v1.UserFollowed", "twitterlike.events.v1.UserUnfollowed"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("events = %v, want %v (no events for no-op calls)", got, want)
	}

	if _, err := svc.GetCounts(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("counts unknown: err = %v", err)
	}
}

func TestListsAndPagination(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4)
	for _, f := range []int64{2, 3, 4} {
		if err := svc.Follow(ctx, f, 1); err != nil {
			t.Fatal(err)
		}
	}

	p1, err := svc.ListFollowers(ctx, 0, 1, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.UserIDs) != 2 || p1.UserIDs[0] != 4 || p1.UserIDs[1] != 3 || p1.NextPageToken == "" {
		t.Fatalf("page 1 = %+v, want [4 3] + token", p1)
	}
	p2, err := svc.ListFollowers(ctx, 0, 1, 2, p1.NextPageToken)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.UserIDs) != 1 || p2.UserIDs[0] != 2 || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %+v, want [2] and no token", p2)
	}
	// 剛好整頁時不應有多餘的下一頁
	if p, _ := svc.ListFollowers(ctx, 0, 1, 3, ""); len(p.UserIDs) != 3 || p.NextPageToken != "" {
		t.Errorf("exact page = %+v", p)
	}

	fl, err := svc.ListFollowing(ctx, 0, 2, 0, "")
	if err != nil || len(fl.UserIDs) != 1 || fl.UserIDs[0] != 1 {
		t.Errorf("following(2) = %+v, %v", fl, err)
	}
	if p, err := svc.ListFollowing(ctx, 0, 1, 0, ""); err != nil || len(p.UserIDs) != 0 {
		t.Errorf("following(1) = %+v, %v", p, err)
	}

	for name, call := range map[string]func() error{
		"bad token":      func() error { _, err := svc.ListFollowers(ctx, 0, 1, 10, "garbage"); return err },
		"page too large": func() error { _, err := svc.ListFollowers(ctx, 0, 1, MaxPageSize+1, ""); return err },
		"negative page":  func() error { _, err := svc.ListFollowing(ctx, 0, 1, -1, ""); return err },
	} {
		if err := call(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := svc.ListFollowers(ctx, 0, 999, 10, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: err = %v", err)
	}
}

func TestRelationships(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4)
	_ = svc.Follow(ctx, 1, 2)
	_ = svc.Follow(ctx, 3, 1)
	_ = svc.Follow(ctx, 1, 3)

	rs, err := svc.GetRelationships(ctx, 1, []int64{2, 3, 4, 2})
	if err != nil {
		t.Fatal(err)
	}
	want := []Relationship{
		{UserID: 2, Following: true},
		{UserID: 3, Following: true, FollowedBy: true},
		{UserID: 4},
	}
	if len(rs) != len(want) {
		t.Fatalf("got %+v", rs)
	}
	for i := range want {
		if rs[i] != want[i] {
			t.Errorf("rs[%d] = %+v, want %+v", i, rs[i], want[i])
		}
	}
	if _, err := svc.GetRelationships(ctx, 1, make([]int64, MaxRelationshipsReq+1)); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("too many: err = %v", err)
	}
}

func TestFollowLimit(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	if _, err := svc.pool.Exec(ctx, `INSERT INTO user_counts (user_id, following_count) VALUES (1, $1)`, MaxFollowing); err != nil {
		t.Fatal(err)
	}
	if err := svc.Follow(ctx, 1, 2); !errors.Is(err, ErrFollowLimit) {
		t.Fatalf("err = %v, want ErrFollowLimit", err)
	}
	// 整個交易回滾：沒有關係、對方計數未變、沒有事件
	if r, _ := svc.GetRelationships(ctx, 1, []int64{2}); r[0].Following {
		t.Error("follow persisted despite limit")
	}
	if c := counts(t, svc, 2); c.Followers != 0 {
		t.Errorf("followee count changed: %+v", c)
	}
	if len(events(t, svc)) != 0 {
		t.Error("event emitted despite limit")
	}
}

// A 與 B 同時互相追蹤／取消：不可死結，計數必須與 follows 表一致。
func TestConcurrentMutualFollowIsConsistent(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := range 50 {
		for _, pair := range [][2]int64{{1, 2}, {2, 1}} {
			wg.Go(func() {
				var err error
				if i%2 == 0 {
					err = svc.Follow(ctx, pair[0], pair[1])
				} else {
					err = svc.Unfollow(ctx, pair[0], pair[1])
				}
				if err != nil {
					errs <- err
				}
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent op failed (deadlock?): %v", err)
	}
	for _, u := range []int64{1, 2} {
		var followers, following int64
		_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM follows WHERE followee_id = $1`, u).Scan(&followers)
		_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM follows WHERE follower_id = $1`, u).Scan(&following)
		if c := counts(t, svc, u); c.Followers != followers || c.Following != following {
			t.Errorf("user %d counts %+v, actual followers=%d following=%d", u, c, followers, following)
		}
	}
}

func TestDeleteUser(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3)
	_ = svc.Follow(ctx, 1, 2) // 1 追蹤 2
	_ = svc.Follow(ctx, 3, 1) // 3 追蹤 1
	_ = svc.Follow(ctx, 3, 2)

	del := func() error {
		return pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error { return svc.DeleteUser(ctx, tx, 1) })
	}
	if err := del(); err != nil {
		t.Fatal(err)
	}
	if err := del(); err != nil { // 冪等
		t.Fatal(err)
	}
	if c := counts(t, svc, 2); c != (Counts{Followers: 1}) {
		t.Errorf("counts(2) = %+v, want 1 follower (3)", c)
	}
	if c := counts(t, svc, 3); c != (Counts{Following: 1}) {
		t.Errorf("counts(3) = %+v, want following 1 (2)", c)
	}
	if _, err := svc.ListFollowers(ctx, 0, 1, 0, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted user list: err = %v", err)
	}
	if err := svc.Follow(ctx, 2, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("follow deleted user: err = %v", err)
	}
}

func TestListPopularFollowing(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4)
	_ = svc.Follow(ctx, 1, 2)
	_ = svc.Follow(ctx, 1, 3)
	_ = svc.Follow(ctx, 4, 3) // 3 有 2 個追蹤者
	got, err := svc.ListPopularFollowing(ctx, 1, 2)
	if err != nil || len(got) != 1 || got[0] != 3 {
		t.Errorf("popular(1, >=2) = %v, %v; want [3]", got, err)
	}
	if got, _ := svc.ListPopularFollowing(ctx, 1, 1); len(got) != 2 {
		t.Errorf("popular(1, >=1) = %v; want 2 users", got)
	}
	if _, err := svc.ListPopularFollowing(ctx, 1, 0); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("min 0: err = %v", err)
	}
}

func TestTombstone(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3)
	_ = svc.Follow(ctx, 1, 2)
	if err := svc.BuryUser(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error { return svc.DeleteUser(ctx, tx, 1) }); err != nil {
		t.Fatal(err)
	}
	if err := svc.Follow(ctx, 1, 3); !errors.Is(err, ErrUserDeleted) {
		t.Errorf("deleted user follows: err = %v", err)
	}
	if err := svc.Unfollow(ctx, 1, 2); !errors.Is(err, ErrUserDeleted) {
		t.Errorf("deleted user unfollows: err = %v", err)
	}
	if err := svc.Follow(ctx, 3, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("follow deleted user: err = %v", err)
	}
	if c := counts(t, svc, 2); c.Followers != 0 {
		t.Errorf("counts(2) = %+v", c)
	}
}
