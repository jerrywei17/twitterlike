package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/migrations"
)

func TestValidateText(t *testing.T) {
	tests := []struct {
		name string
		text string
		ok   bool
	}{
		{"normal", "hello", true},
		{"cjk at limit", strings.Repeat("字", MaxTextLen), true},
		{"empty", "", false},
		{"whitespace only", " \n\t", false},
		{"too long", strings.Repeat("a", MaxTextLen+1), false},
		{"invalid utf8", "\xff", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateText(tt.text)
			if tt.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestServiceIntegration(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()

	created, err := svc.Create(ctx, 42, "第一則貼文", 0, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("get returns created tweet", func(t *testing.T) {
		got, err := svc.Get(ctx, 0, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(created, got); diff != "" {
			t.Errorf("mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("get missing", func(t *testing.T) {
		if _, err := svc.Get(ctx, 0, 1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("outbox has event in same tx", func(t *testing.T) {
		var topic, eventType string
		var payload []byte
		err := pool.QueryRow(ctx, `SELECT topic, event_type, payload FROM outbox WHERE published_at IS NULL`).Scan(&topic, &eventType, &payload)
		if err != nil {
			t.Fatal(err)
		}
		if topic != TopicTweetEvents || eventType != "twitterlike.events.v1.TweetCreated" {
			t.Errorf("topic = %q, event_type = %q", topic, eventType)
		}
		var ev eventsv1.TweetCreated
		if err := proto.Unmarshal(payload, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.GetTweetId() != created.ID || ev.GetAuthorId() != 42 {
			t.Errorf("event = %v", &ev)
		}
	})

	t.Run("batch get keeps request order and drops missing/duplicates", func(t *testing.T) {
		second, err := svc.Create(ctx, 7, "second", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.BatchGet(ctx, 0, []int64{second.ID, 1, created.ID, second.ID})
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]View{second, created}, got); diff != "" {
			t.Errorf("mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("batch get too many", func(t *testing.T) {
		_, err := svc.BatchGet(ctx, 0, make([]int64, MaxBatchSize+1))
		if !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v, want ErrInvalidArgument", err)
		}
	})

	t.Run("invalid text writes nothing", func(t *testing.T) {
		if _, err := svc.Create(ctx, 42, "", 0, nil); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM tweets`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("tweets count = %d, want 2", n)
		}
	})
}

func TestRepliesDeleteAndLists(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()
	mustCreate := func(author int64, text string, replyTo int64) View {
		t.Helper()
		tw, err := svc.Create(ctx, author, text, replyTo, nil)
		if err != nil {
			t.Fatal(err)
		}
		return tw
	}
	get := func(id int64) View {
		t.Helper()
		tw, err := svc.Get(ctx, 0, id)
		if err != nil {
			t.Fatal(err)
		}
		return tw
	}
	texts := func(p Page) []string {
		var out []string
		for _, tw := range p.Tweets {
			out = append(out, tw.Text)
		}
		return out
	}

	root := mustCreate(1, "root", 0)
	r1 := mustCreate(2, "r1", root.ID)
	r2 := mustCreate(1, "r2", root.ID)
	r1a := mustCreate(3, "r1a", r1.ID)

	t.Run("reply fields", func(t *testing.T) {
		if root.ConversationID != root.ID || root.InReplyToTweetID != 0 {
			t.Errorf("root = %+v", root)
		}
		if r1a.InReplyToTweetID != r1.ID || r1a.InReplyToUserID != 2 || r1a.ConversationID != root.ID {
			t.Errorf("nested reply = %+v", r1a)
		}
		if c := get(root.ID).ReplyCount; c != 2 {
			t.Errorf("root reply_count = %d, want 2 (direct replies only)", c)
		}
		if _, err := svc.Create(ctx, 1, "x", 999, nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("reply to missing: err = %v", err)
		}
		var ev eventsv1.TweetCreated
		var payload []byte
		_ = pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.TweetCreated' ORDER BY id DESC LIMIT 1`).Scan(&payload)
		_ = proto.Unmarshal(payload, &ev)
		if ev.GetInReplyToTweetId() != r1.ID || ev.GetConversationId() != root.ID || ev.GetInReplyToUserId() != 2 {
			t.Errorf("event = %v", &ev)
		}
	})

	t.Run("list replies oldest first with pagination", func(t *testing.T) {
		p1, err := svc.ListReplies(ctx, 0, root.ID, 1, "")
		if err != nil || !cmp.Equal(texts(p1), []string{"r1"}) || p1.NextPageToken == "" {
			t.Fatalf("page 1 = %v %q %v", texts(p1), p1.NextPageToken, err)
		}
		p2, err := svc.ListReplies(ctx, 0, root.ID, 1, p1.NextPageToken)
		if err != nil || !cmp.Equal(texts(p2), []string{"r2"}) || p2.NextPageToken != "" {
			t.Fatalf("page 2 = %v %q %v", texts(p2), p2.NextPageToken, err)
		}
	})

	t.Run("user tweets: posts only vs with replies", func(t *testing.T) {
		posts, _ := svc.ListByAuthor(ctx, 0, 1, false, 0, "")
		all, _ := svc.ListByAuthor(ctx, 0, 1, true, 0, "")
		if !cmp.Equal(texts(posts), []string{"root"}) || !cmp.Equal(texts(all), []string{"r2", "root"}) {
			t.Errorf("posts = %v, all = %v", texts(posts), texts(all))
		}
		p1, _ := svc.ListByAuthor(ctx, 0, 1, true, 1, "")
		p2, _ := svc.ListByAuthor(ctx, 0, 1, true, 1, p1.NextPageToken)
		if !cmp.Equal(texts(p1), []string{"r2"}) || !cmp.Equal(texts(p2), []string{"root"}) || p2.NextPageToken != "" {
			t.Errorf("paged = %v %v", texts(p1), texts(p2))
		}
		for _, c := range []struct {
			size  int32
			token string
		}{{MaxPageSize + 1, ""}, {-1, ""}, {5, "junk"}} {
			if _, err := svc.ListByAuthor(ctx, 0, 1, false, c.size, c.token); !errors.Is(err, ErrInvalidArgument) {
				t.Errorf("size=%d token=%q: err = %v", c.size, c.token, err)
			}
		}
	})

	t.Run("delete", func(t *testing.T) {
		if err := svc.Delete(ctx, 1, r1.ID); !errors.Is(err, ErrPermissionDenied) {
			t.Errorf("delete others: err = %v", err)
		}
		if err := svc.Delete(ctx, 2, r1.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(ctx, 2, r1.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete twice: err = %v", err)
		}
		if c := get(root.ID).ReplyCount; c != 1 {
			t.Errorf("root reply_count after delete = %d, want 1", c)
		}
		// 刪除被回覆的貼文：回覆保留；之後刪除該回覆不會出錯
		if err := svc.Delete(ctx, 1, root.ID); err != nil {
			t.Fatal(err)
		}
		if got := get(r2.ID); got.InReplyToTweetID != root.ID {
			t.Errorf("orphan reply = %+v", got)
		}
		if err := svc.Delete(ctx, 1, r2.ID); err != nil {
			t.Fatalf("delete orphan reply: %v", err)
		}
		if _, err := svc.Create(ctx, 1, "x", root.ID, nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("reply to deleted: err = %v", err)
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE event_type = 'twitterlike.events.v1.TweetDeleted'`).Scan(&n)
		if n != 3 {
			t.Errorf("TweetDeleted events = %d, want 3", n)
		}
	})
}

// 同一則貼文同時被刪除多次：只有一次成功，回覆數只扣一次。
func TestConcurrentDelete(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()
	root, _ := svc.Create(ctx, 1, "root", 0, nil)
	_, _ = svc.Create(ctx, 2, "keep", root.ID, nil)
	reply, _ := svc.Create(ctx, 2, "reply", root.ID, nil)

	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 10 {
		wg.Go(func() {
			if err := svc.Delete(ctx, 2, reply.ID); err == nil {
				ok.Add(1)
			} else if !errors.Is(err, ErrNotFound) {
				t.Errorf("unexpected err: %v", err)
			}
		})
	}
	wg.Wait()
	got, _ := svc.Get(ctx, 0, root.ID)
	if ok.Load() != 1 || got.ReplyCount != 1 {
		t.Errorf("successes = %d, reply_count = %d; want 1, 1", ok.Load(), got.ReplyCount)
	}
}

func TestRecentIDsAndPurge(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()
	mk := func(author int64, replyTo int64) View {
		t.Helper()
		tw, err := svc.Create(ctx, author, "x", replyTo, nil)
		if err != nil {
			t.Fatal(err)
		}
		return tw
	}
	a1, a2, a3 := mk(1, 0), mk(1, 0), mk(1, 0)
	b1 := mk(2, 0)
	mk(1, b1.ID) // 1 回覆 2：不算在近期貼文；刪除帳號時要扣 b1 的回覆數
	mk(1, a1.ID) // 自己回覆自己
	mk(2, a2.ID) // 2 回覆 1：1 刪除後成為孤兒回覆

	got, err := svc.RecentIDsByAuthors(ctx, []int64{1, 2, 3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !cmp.Equal(got, map[int64][]int64{1: {a3.ID, a2.ID}, 2: {b1.ID}}) {
		t.Errorf("recent = %v", got)
	}
	for _, c := range []struct {
		users []int64
		per   int32
	}{{make([]int64, MaxRecentUsers+1), 1}, {[]int64{1}, 0}, {[]int64{1}, MaxRecentPerUser + 1}} {
		if _, err := svc.RecentIDsByAuthors(ctx, c.users, c.per); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("users=%d per=%d: err = %v", len(c.users), c.per, err)
		}
	}

	res, err := svc.DeleteAllByAuthor(ctx, 1)
	if err != nil || res.Tweets != 5 {
		t.Fatalf("purge = %+v, %v; want 5 tweets", res, err)
	}
	if res, err := svc.DeleteAllByAuthor(ctx, 1); err != nil || res != (PurgeResult{}) { // 重送
		t.Fatalf("purge again = %+v, %v", res, err)
	}
	b, _ := svc.Get(ctx, 0, b1.ID)
	if b.ReplyCount != 0 {
		t.Errorf("b1 reply_count = %d, want 0", b.ReplyCount)
	}
	var left int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM tweets`).Scan(&left)
	if left != 2 {
		t.Errorf("remaining tweets = %d, want 2 (user 2's)", left)
	}
}

// 超過一批的貼文也要全部刪除。
func TestPurgeMultipleBatches(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO tweets (id, author_id, text, created_at, conversation_id)
		SELECT g, 1, 'x', now(), g FROM generate_series(1, $1) g`, purgeBatchSize*2+5); err != nil {
		t.Fatal(err)
	}
	res, err := svc.DeleteAllByAuthor(ctx, 1)
	if err != nil || res.Tweets != purgeBatchSize*2+5 {
		t.Fatalf("purge = %+v, %v", res, err)
	}
}
