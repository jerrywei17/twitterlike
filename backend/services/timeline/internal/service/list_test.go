package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"connectrpc.com/connect"

	listv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

type fakeLists map[int64][]int64

func (f fakeLists) ListListMembers(_ context.Context, r *listv1.ListListMembersRequest) (*listv1.ListListMembersResponse, error) {
	m, ok := f[r.GetListId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("list not found"))
	}
	return &listv1.ListListMembersResponse{UserIds: m}, nil
}

func TestListTimeline(t *testing.T) {
	ctx := context.Background()
	st := store.New(redistest.New(t))
	f := &fakes{
		tweets: map[int64]*tweetv1.Tweet{
			// 成員 2、3 的貼文；4 不是成員
			10: {Id: 10, AuthorId: 2}, 11: {Id: 11, AuthorId: 3}, 12: {Id: 12, AuthorId: 4}, 13: {Id: 13, AuthorId: 2},
		},
		profiles: map[int64]*userv1.Profile{2: {UserId: 2}, 3: {UserId: 3}, 4: {UserId: 4}},
		muted:    map[int64][]int64{7: {3}},
	}
	// 2 的近期貼文已在 Redis（有完整標記）；3 沒有，第一次讀取時重建
	_ = st.AddTweet(ctx, 2, 10)
	_ = st.AddTweet(ctx, 2, 13)
	if err := rebuild.New(st, f, f).UserLists(ctx, []int64{2}); err != nil {
		t.Fatal(err)
	}
	svc := New(st, f, f, f, rebuild.New(st, f, f), 10).WithLists(fakeLists{100: {2, 3}, 200: {}})
	ids := func(viewer int64, size int32, token string) ([]int64, string) {
		t.Helper()
		p, err := svc.ListTimeline(ctx, viewer, 100, size, token)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, it := range p.Items {
			out = append(out, it.GetTweet().GetId())
		}
		return out, p.NextPageToken
	}

	got, next := ids(0, 2, "")
	if !slices.Equal(got, []int64{13, 11}) || next == "" {
		t.Fatalf("page 1 = %v %q", got, next)
	}
	if got, next = ids(0, 2, next); !slices.Equal(got, []int64{10}) || next != "" {
		t.Errorf("page 2 = %v %q", got, next)
	}
	// 讀者靜音的成員略過
	if got, _ := ids(7, 10, ""); !slices.Equal(got, []int64{13, 10}) {
		t.Errorf("muted = %v", got)
	}
	if p, err := svc.ListTimeline(ctx, 0, 200, 0, ""); err != nil || len(p.Items) != 0 {
		t.Errorf("empty list = %+v, %v", p, err)
	}
	if _, err := svc.ListTimeline(ctx, 0, 999, 0, ""); !errors.Is(err, ErrListNotFound) {
		t.Errorf("missing list: err = %v", err)
	}
}
