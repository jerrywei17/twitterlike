package store

import (
	"context"
	"slices"
	"testing"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/redistest"
)

// 超過 2^53 的 Snowflake ID，相差 1 也要能正確排序（float64 score 會失真）。
const base = int64(121621975838752768)

func TestStore(t *testing.T) {
	ctx := context.Background()
	s := New(redistest.New(t)).WithCaps(5, 3)
	page := func(keys []string, before, limit int64) []int64 {
		t.Helper()
		ids, err := s.Page(ctx, keys, before, limit)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	want := func(got []int64, offs ...int64) {
		t.Helper()
		w := make([]int64, len(offs))
		for i, o := range offs {
			w[i] = base + o
		}
		if !slices.Equal(got, w) {
			t.Errorf("got %v, want %v", got, w)
		}
	}

	// 作者 1 發 4 則：近期貼文上限 3，作者首頁含自己的貼文
	for i := range int64(4) {
		if err := s.AddTweet(ctx, 1, base+i); err != nil {
			t.Fatal(err)
		}
	}
	want(page([]string{UserKey(1)}, 0, 10), 3, 2, 1)
	want(page([]string{HomeKey(1)}, 0, 10), 3, 2, 1, 0)

	// 分頁：游標精確到 ID（相差 1）
	want(page([]string{HomeKey(1)}, 0, 2), 3, 2)
	want(page([]string{HomeKey(1)}, base+2, 2), 1, 0)
	want(page([]string{HomeKey(1)}, base, 2))

	// 推送、上限 5、重複推送冪等
	for _, id := range []int64{10, 11, 12, 13, 14, 15, 15} {
		if err := s.PushToHomes(ctx, []int64{2, 3}, base+id); err != nil {
			t.Fatal(err)
		}
	}
	want(page([]string{HomeKey(2)}, 0, 10), 15, 14, 13, 12, 11)

	// 回填與移除
	if err := s.Backfill(ctx, 4, 1, 2); err != nil {
		t.Fatal(err)
	}
	want(page([]string{HomeKey(4)}, 0, 10), 3, 2)
	if err := s.RemoveAuthor(ctx, 4, 1); err != nil {
		t.Fatal(err)
	}
	want(page([]string{HomeKey(4)}, 0, 10))
	if err := s.Backfill(ctx, 4, 999, 2); err != nil { // 沒有貼文的作者
		t.Fatal(err)
	}

	// 合併多個 key：去重、排序
	want(page([]string{HomeKey(2), UserKey(1), HomeKey(1), "tl:home:missing"}, 0, 4), 15, 14, 13, 12)
	want(page([]string{HomeKey(2), UserKey(1), HomeKey(1)}, base+11, 10), 3, 2, 1, 0)

	// 完整標記：不出現在分頁、回填、移除中，也不被裁掉
	if c, _ := s.Complete(ctx, HomeKey(5)); c[0] {
		t.Error("new key marked complete")
	}
	if err := s.FillHome(ctx, 5, []int64{base + 20, base + 21}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{22, 23, 24, 25, 26} {
		_ = s.PushToHomes(ctx, []int64{5}, base+id)
	}
	if c, _ := s.Complete(ctx, HomeKey(5), HomeKey(6)); !c[0] || c[1] {
		t.Errorf("complete = %v, want [true false]", c)
	}
	want(page([]string{HomeKey(5)}, 0, 10), 26, 25, 24, 23, 22)
	if err := s.FillUser(ctx, 7, []int64{base + 30}); err != nil {
		t.Fatal(err)
	}
	_ = s.Backfill(ctx, 8, 7, 5)
	want(page([]string{HomeKey(8)}, 0, 10), 30)
	if c, _ := s.Complete(ctx, HomeKey(8)); c[0] {
		t.Error("backfill copied the completeness marker")
	}
	_ = s.FillHome(ctx, 8, nil)
	_ = s.RemoveAuthor(ctx, 8, 7)
	if c, _ := s.Complete(ctx, HomeKey(8)); !c[0] {
		t.Error("RemoveAuthor removed the completeness marker")
	}

	if err := s.DeleteUser(ctx, 1); err != nil {
		t.Fatal(err)
	}
	want(page([]string{HomeKey(1), UserKey(1)}, 0, 10))
}
