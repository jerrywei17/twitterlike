package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

func editedEvents(t *testing.T, svc *Service) []*eventsv1.TweetEdited {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(), `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.TweetEdited' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*eventsv1.TweetEdited
	for rows.Next() {
		var b []byte
		_ = rows.Scan(&b)
		ev := &eventsv1.TweetEdited{}
		if err := proto.Unmarshal(b, ev); err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

func TestEdit(t *testing.T) {
	svc, ctx := newSvc(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.WithUsers(&fakeUsers{byHandle: map[string]int64{"alice_1": 11, "bob_b": 12}})

	v, err := svc.Create(ctx, 1, "hello @alice_1 #old", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := EditableUntil(v.Tweet); !got.Equal(now.Add(EditWindow)) {
		t.Errorf("editable until = %v", got)
	}

	// 不是作者、空白、轉推都不行
	if _, err := svc.Edit(ctx, 2, v.ID, "x"); !errors.Is(err, ErrPermissionDenied) {
		t.Errorf("other user: err = %v", err)
	}
	if _, err := svc.Edit(ctx, 1, v.ID, "  "); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("blank: err = %v", err)
	}
	rt, _ := svc.Retweet(ctx, 1, v.ID)
	if _, err := svc.Edit(ctx, 1, rt.ID, "x"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("retweet: err = %v", err)
	}
	if _, err := svc.Edit(ctx, 1, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: err = %v", err)
	}

	// 編輯：文字、提及、標籤一起更新；只有新增的提及進事件
	now = now.Add(time.Minute)
	e, err := svc.Edit(ctx, 1, v.ID, "hi @alice_1 @bob_b #new")
	if err != nil {
		t.Fatal(err)
	}
	if e.Text != "hi @alice_1 @bob_b #new" || e.EditCount != 1 || !e.EditedAt.Time.Equal(now) || !slices.Equal(e.Tweet.Hashtags, []string{"new"}) || len(e.Mentions()) != 2 {
		t.Fatalf("edited = %+v", e.Tweet)
	}
	evs := editedEvents(t, svc)
	if len(evs) != 1 || !slices.Equal(evs[0].GetNewlyMentionedUserIds(), []int64{12}) {
		t.Errorf("events = %v", evs)
	}
	// 搜尋以新的文字為準
	if p, _ := svc.Search(ctx, 0, "#new", 10, ""); len(p.Tweets) != 1 {
		t.Errorf("search #new = %d tweets", len(p.Tweets))
	}
	if p, _ := svc.Search(ctx, 0, "#old", 10, ""); len(p.Tweets) != 0 {
		t.Errorf("search #old = %d tweets", len(p.Tweets))
	}

	// 文字不變不算一次
	if e, _ := svc.Edit(ctx, 1, v.ID, "hi @alice_1 @bob_b #new"); e.EditCount != 1 {
		t.Errorf("no-op edit count = %d", e.EditCount)
	}

	// 版本：最新在前，最後是原文（發文時間）
	vs, err := svc.ListEdits(ctx, 0, v.ID)
	if err != nil || len(vs) != 2 || vs[0].Text != e.Text || vs[1].Text != "hello @alice_1 #old" || !vs[1].CreatedAt.Equal(v.CreatedAt) || !vs[0].CreatedAt.Equal(now) {
		t.Fatalf("versions = %+v, %v", vs, err)
	}
	// 轉推列出原文的版本
	if vs, _ := svc.ListEdits(ctx, 0, rt.ID); len(vs) != 2 {
		t.Errorf("versions via retweet = %d", len(vs))
	}

	// 次數上限
	for i := 2; i <= MaxEdits; i++ {
		if _, err := svc.Edit(ctx, 1, v.ID, "v"+string(rune('0'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Edit(ctx, 1, v.ID, "one more"); !errors.Is(err, ErrEditLimit) {
		t.Errorf("over limit: err = %v", err)
	}
	if got, _ := svc.Get(ctx, 0, v.ID); !EditableUntil(got.Tweet).IsZero() {
		t.Errorf("editable after limit")
	}
	if vs, _ := svc.ListEdits(ctx, 0, v.ID); len(vs) != MaxEdits+1 {
		t.Errorf("versions = %d", len(vs))
	}

	// 時限
	w, _ := svc.Create(ctx, 1, "late", 0, nil)
	now = now.Add(EditWindow)
	if _, err := svc.Edit(ctx, 1, w.ID, "too late"); !errors.Is(err, ErrEditWindowClosed) {
		t.Errorf("after window: err = %v", err)
	}
}

func TestEditMediaTweetMayBeBlank(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	media.add(1, 1)
	v, err := svc.Create(ctx, 1, "caption", 0, []MediaInput{{MediaID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := svc.Edit(ctx, 1, v.ID, "   ")
	if err != nil || e.Text != "" || len(e.Media) != 1 {
		t.Fatalf("edit = %q media %d, %v", e.Text, len(e.Media), err)
	}
}
