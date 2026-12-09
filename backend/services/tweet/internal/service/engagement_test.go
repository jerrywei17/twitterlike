package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/migrations"
)

func newSvc(t *testing.T) (*Service, context.Context) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	return New(pool, ids), context.Background()
}

func eventTypes(t *testing.T, svc *Service) map[string]int {
	t.Helper()
	rows, _ := svc.pool.Query(context.Background(), `SELECT event_type FROM outbox`)
	types, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]int{}
	for _, ty := range types {
		m[ty[len("twitterlike.events.v1."):]]++
	}
	return m
}

func TestLikes(t *testing.T) {
	svc, ctx := newSvc(t)
	tw, _ := svc.Create(ctx, 1, "hello", 0, nil)
	rt, _ := svc.Retweet(ctx, 3, tw.ID)

	for range 2 { // 冪等
		if err := svc.Like(ctx, 2, tw.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Like(ctx, 3, rt.ID); err != nil { // 對轉推按讚 → 原文
		t.Fatal(err)
	}
	if err := svc.Like(ctx, 2, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("like missing: err = %v", err)
	}

	v, _ := svc.Get(ctx, 2, tw.ID)
	if v.LikeCount != 2 || !v.Liked || v.Retweeted {
		t.Errorf("viewer 2 sees %+v", v)
	}
	if v, _ := svc.Get(ctx, 0, tw.ID); v.Liked {
		t.Error("anonymous viewer sees liked")
	}
	users, _ := svc.ListLikingUsers(ctx, 0, tw.ID, 0, "")
	if len(users.UserIDs) != 2 || users.UserIDs[0] != 3 {
		t.Errorf("liking users = %v, want [3 2]", users.UserIDs)
	}
	liked, _ := svc.ListLiked(ctx, 0, 2, 0, "")
	if len(liked.Tweets) != 1 || liked.Tweets[0].ID != tw.ID {
		t.Errorf("liked by 2 = %+v", liked.Tweets)
	}

	for range 2 {
		if err := svc.Unlike(ctx, 2, tw.ID); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := svc.Get(ctx, 2, tw.ID); v.LikeCount != 1 || v.Liked {
		t.Errorf("after unlike: %+v", v)
	}
	if got := eventTypes(t, svc); got["TweetLiked"] != 2 || got["TweetUnliked"] != 1 {
		t.Errorf("events = %v (no events for no-op calls)", got)
	}

	// 刪除貼文：按讚一併刪除；之後取消按讚視為成功
	if err := svc.Delete(ctx, 1, tw.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListLiked(ctx, 0, 3, 0, ""); len(p.Tweets) != 0 {
		t.Errorf("liked list still has deleted tweet: %+v", p.Tweets)
	}
	if err := svc.Unlike(ctx, 3, tw.ID); err != nil {
		t.Errorf("unlike deleted: %v", err)
	}
}

func TestRetweets(t *testing.T) {
	svc, ctx := newSvc(t)
	orig, _ := svc.Create(ctx, 1, "original", 0, nil)

	rt, err := svc.Retweet(ctx, 2, orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rt.RetweetOfTweetID != orig.ID || rt.RetweetOfUserID != 1 || rt.Original == nil || rt.Original.Text != "original" || !rt.Original.Retweeted {
		t.Fatalf("retweet = %+v original=%+v", rt, rt.Original)
	}
	again, _ := svc.Retweet(ctx, 2, orig.ID)
	viaRetweet, _ := svc.Retweet(ctx, 2, rt.ID) // 轉推「轉推」→ 原文
	if again.ID != rt.ID || viaRetweet.ID != rt.ID {
		t.Errorf("retweet not idempotent: %d %d %d", rt.ID, again.ID, viaRetweet.ID)
	}
	rt3, _ := svc.Retweet(ctx, 3, rt.ID)
	if rt3.RetweetOfTweetID != orig.ID {
		t.Errorf("retweet of retweet points to %d", rt3.RetweetOfTweetID)
	}
	if v, _ := svc.Get(ctx, 2, orig.ID); v.RetweetCount != 2 || !v.Retweeted {
		t.Errorf("original = %+v", v)
	}
	users, _ := svc.ListRetweetingUsers(ctx, 0, orig.ID, 0, "")
	if len(users.UserIDs) != 2 || users.UserIDs[0] != 3 {
		t.Errorf("retweeting users = %v", users.UserIDs)
	}
	// 個人頁面含轉推；回覆轉推 → 回覆原文
	posts, _ := svc.ListByAuthor(ctx, 0, 2, false, 0, "")
	if len(posts.Tweets) != 1 || posts.Tweets[0].Original == nil {
		t.Errorf("profile of 2 = %+v", posts.Tweets)
	}
	reply, err := svc.Create(ctx, 4, "reply", rt.ID, nil)
	if err != nil || reply.InReplyToTweetID != orig.ID {
		t.Errorf("reply to retweet = %+v, %v", reply, err)
	}

	// 取消轉推（給原文或轉推 ID 皆可），冪等
	if err := svc.Unretweet(ctx, 2, rt.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Unretweet(ctx, 2, orig.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, 0, rt.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("unretweeted row still exists: %v", err)
	}
	if v, _ := svc.Get(ctx, 2, orig.ID); v.RetweetCount != 1 || v.Retweeted {
		t.Errorf("after unretweet = %+v", v)
	}

	// 刪除原文：轉推一併刪除
	if err := svc.Delete(ctx, 1, orig.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, 0, rt3.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("retweet of deleted original: %v", err)
	}
	if _, err := svc.Retweet(ctx, 5, orig.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("retweet deleted: %v", err)
	}
	got := eventTypes(t, svc)
	// 建立：原文、2 的轉推、3 的轉推、回覆；刪除：取消轉推、刪除原文
	if got["TweetCreated"] != 4 || got["TweetDeleted"] != 2 {
		t.Errorf("events = %v", got)
	}
}

func TestBatchGetDropsOrphanRetweets(t *testing.T) {
	svc, ctx := newSvc(t)
	orig, _ := svc.Create(ctx, 1, "o", 0, nil)
	rt, _ := svc.Retweet(ctx, 2, orig.ID)
	_ = svc.Like(ctx, 9, orig.ID)
	vs, err := svc.BatchGet(ctx, 9, []int64{rt.ID, orig.ID})
	if err != nil || len(vs) != 2 || vs[0].Original == nil || !vs[0].Original.Liked || vs[0].Liked || !vs[1].Liked {
		t.Fatalf("batch = %+v, %v", vs, err)
	}
	// 模擬帳號清除途中：原文已刪除但轉推列還在
	if _, err := svc.pool.Exec(ctx, `DELETE FROM tweets WHERE id = $1`, orig.ID); err != nil {
		t.Fatal(err)
	}
	if vs, _ := svc.BatchGet(ctx, 0, []int64{rt.ID}); len(vs) != 0 {
		t.Errorf("orphan retweet returned: %+v", vs)
	}
}

func TestPurgeDeletedUser(t *testing.T) {
	svc, ctx := newSvc(t)
	other, _ := svc.Create(ctx, 2, "other", 0, nil)
	own, _ := svc.Create(ctx, 1, "own", 0, nil)
	_, _ = svc.Retweet(ctx, 1, other.ID)          // 1 轉推 2
	_, _ = svc.Retweet(ctx, 3, own.ID)            // 3 轉推 1
	_ = svc.Like(ctx, 1, other.ID)                // 1 按讚 2
	_ = svc.Like(ctx, 3, own.ID)                  // 3 按讚 1（隨貼文刪除）
	_, _ = svc.Create(ctx, 1, "r", other.ID, nil) // 1 回覆 2
	_ = svc.Bookmark(ctx, 1, other.ID)            // 1 的書籤

	res, err := svc.DeleteAllByAuthor(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res != (PurgeResult{Tweets: 3, RetweetsOfUser: 1, Likes: 1, Bookmarks: 1}) {
		t.Errorf("purge = %+v", res)
	}
	v, _ := svc.Get(ctx, 0, other.ID)
	if v.LikeCount != 0 || v.RetweetCount != 0 || v.ReplyCount != 0 {
		t.Errorf("counts not restored: %+v", v)
	}
	var left int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM tweets`).Scan(&left)
	if left != 1 {
		t.Errorf("tweets left = %d, want 1", left)
	}

	// 墓碑：刪除後（舊 token）的所有寫入都被拒絕
	for name, call := range map[string]func() error{
		"create":    func() error { _, err := svc.Create(ctx, 1, "zombie", 0, nil); return err },
		"like":      func() error { return svc.Like(ctx, 1, other.ID) },
		"retweet":   func() error { _, err := svc.Retweet(ctx, 1, other.ID); return err },
		"unlike":    func() error { return svc.Unlike(ctx, 1, other.ID) },
		"unretweet": func() error { return svc.Unretweet(ctx, 1, other.ID) },
	} {
		if err := call(); !errors.Is(err, tombstone.ErrUserDeleted) {
			t.Errorf("%s after delete: err = %v", name, err)
		}
	}
}

// 帳號清除與同一使用者的寫入同時進行：清除完成後不得殘留任何資料。
func TestPurgeRacesWithWrites(t *testing.T) {
	svc, ctx := newSvc(t)
	target, _ := svc.Create(ctx, 2, "target", 0, nil)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { _, _ = svc.Create(ctx, 1, "x", 0, nil) })
		wg.Go(func() { _ = svc.Like(ctx, 1, target.ID) })
	}
	wg.Go(func() {
		if _, err := svc.DeleteAllByAuthor(ctx, 1); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	var tweets, likes int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM tweets WHERE author_id = 1`).Scan(&tweets)
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM likes WHERE user_id = 1`).Scan(&likes)
	v, _ := svc.Get(ctx, 0, target.ID)
	if tweets != 0 || likes != 0 || v.LikeCount != 0 {
		t.Errorf("left behind: tweets=%d likes=%d like_count=%d", tweets, likes, v.LikeCount)
	}
}

// 多人同時對同一則貼文按讚與取消：計數與實際一致、沒有死結。
func TestConcurrentLikes(t *testing.T) {
	svc, ctx := newSvc(t)
	tw, _ := svc.Create(ctx, 1, "hot", 0, nil)
	var wg sync.WaitGroup
	for u := range int64(30) {
		wg.Go(func() {
			if err := svc.Like(ctx, 100+u, tw.ID); err != nil {
				t.Error(err)
			}
			if u%3 == 0 {
				if err := svc.Unlike(ctx, 100+u, tw.ID); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	var actual int64
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM likes WHERE tweet_id = $1`, tw.ID).Scan(&actual)
	if v, _ := svc.Get(ctx, 0, tw.ID); v.LikeCount != actual || actual != 20 {
		t.Errorf("like_count = %d, actual = %d, want 20", v.LikeCount, actual)
	}
}
