package service

import (
	"errors"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
)

func TestQuotes(t *testing.T) {
	svc, ctx := newSvc(t)
	orig, err := svc.Create(ctx, 1, "原文 #go", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := svc.Retweet(ctx, 3, orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	quoteCount := func() int64 {
		t.Helper()
		v, err := svc.Get(ctx, 0, orig.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.QuoteCount
	}

	// 引用：回傳值附上原文；引用轉推時改為原文
	q1, err := svc.Post(ctx, 2, Draft{Text: "說得好", QuoteOf: orig.ID})
	if err != nil {
		t.Fatal(err)
	}
	if q1.QuotedTweetID != orig.ID || q1.Quoted == nil || q1.Quoted.Text != "原文 #go" {
		t.Fatalf("quote = %+v", q1)
	}
	q2, err := svc.Post(ctx, 3, Draft{Text: "引用轉推", QuoteOf: rt.ID})
	if err != nil || q2.QuotedTweetID != orig.ID {
		t.Fatalf("quote of retweet = %+v, %v", q2, err)
	}
	if n := quoteCount(); n != 2 {
		t.Errorf("quote_count = %d, want 2", n)
	}

	// 事件帶被引用的貼文與作者
	var payload []byte
	if err := svc.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type LIKE '%TweetCreated' ORDER BY id DESC LIMIT 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var ev eventsv1.TweetCreated
	if err := proto.Unmarshal(payload, &ev); err != nil || ev.GetQuotedTweetId() != orig.ID || ev.GetQuotedUserId() != 1 {
		t.Errorf("event = %v, %v", &ev, err)
	}

	// 列表：最新在前
	p, err := svc.ListQuotes(ctx, 0, orig.ID, 0, "")
	if err != nil || !slices.Equal(ids(p.Tweets), []int64{q2.ID, q1.ID}) {
		t.Fatalf("ListQuotes = %v, %v", ids(p.Tweets), err)
	}

	// 錯誤：不存在、空白內文、有封鎖關係
	if _, err := svc.Post(ctx, 2, Draft{Text: "x", QuoteOf: 999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("quote missing: %v", err)
	}
	if _, err := svc.Post(ctx, 2, Draft{Text: " ", QuoteOf: orig.ID}); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("quote empty text: %v", err)
	}
	if err := svc.Block(ctx, 1, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Post(ctx, 4, Draft{Text: "x", QuoteOf: orig.ID}); !errors.Is(err, ErrBlocked) {
		t.Errorf("quote blocked: %v", err)
	}

	// 有封鎖關係的讀者看得到引用，但看不到被引用的原文
	if err := svc.Block(ctx, 5, 1); err != nil {
		t.Fatal(err)
	}
	v, err := svc.Get(ctx, 5, q1.ID)
	if err != nil || v.Quoted != nil || v.QuotedTweetID != orig.ID {
		t.Errorf("blocked viewer: %+v, %v", v, err)
	}

	// 刪除引用：計數減一
	if err := svc.Delete(ctx, 3, q2.ID); err != nil {
		t.Fatal(err)
	}
	if n := quoteCount(); n != 1 {
		t.Errorf("quote_count after delete = %d, want 1", n)
	}

	// 刪除帳號：計數修正
	if _, err := svc.DeleteAllByAuthor(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n := quoteCount(); n != 0 {
		t.Errorf("quote_count after purge = %d, want 0", n)
	}

	// 原文刪除：引用保留，但不附上原文
	q3, err := svc.Post(ctx, 6, Draft{Text: "再引用", QuoteOf: orig.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, 1, orig.ID); err != nil {
		t.Fatal(err)
	}
	v, err = svc.Get(ctx, 0, q3.ID)
	if err != nil || v.Quoted != nil || v.QuotedTweetID != orig.ID {
		t.Errorf("after original deleted: %+v, %v", v, err)
	}

	// 轉推一則引用：原文（引用）附上它引用的貼文
	o2, _ := svc.Create(ctx, 7, "另一則", 0, nil)
	q4, _ := svc.Post(ctx, 8, Draft{Text: "引用另一則", QuoteOf: o2.ID})
	rt2, err := svc.Retweet(ctx, 9, q4.ID)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := svc.BatchGet(ctx, 0, []int64{rt2.ID})
	if err != nil || len(vs) != 1 || vs[0].Original == nil || vs[0].Original.Quoted == nil || vs[0].Original.Quoted.ID != o2.ID {
		t.Errorf("retweet of quote = %+v, %v", vs, err)
	}
}
