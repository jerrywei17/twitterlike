package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
)

func TestFindMentions(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []mentionSpan
	}{
		{"hi @Alice_1 and @bob_b!", []mentionSpan{{"alice_1", 3, 11}, {"bob_b", 16, 22}}},
		{"中文@alice_1，", []mentionSpan{}}, // 前面緊接文字（CJK 字母）不算
		{"中文 @alice_1，好", []mentionSpan{{"alice_1", 3, 11}}},
		{"😀 @alice_1", []mentionSpan{{"alice_1", 2, 10}}}, // emoji 是一個 code point
		{"mail me: a@alice_1.com", []mentionSpan{}},
		{"@abc @abcdefghijklmnop @@alice_1", []mentionSpan{}}, // 太短、太長、@@
		{"(@alice_1)", []mentionSpan{{"alice_1", 1, 9}}},
	} {
		got := findMentions(tc.text)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("findMentions(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

type fakeUsers struct {
	byHandle map[string]int64
	err      error
	calls    int
}

func (f *fakeUsers) BatchGetProfilesByHandle(_ context.Context, r *userv1.BatchGetProfilesByHandleRequest) (*userv1.BatchGetProfilesByHandleResponse, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var out []*userv1.Profile
	for _, h := range r.GetHandles() {
		if id, ok := f.byHandle[strings.ToLower(h)]; ok {
			out = append(out, &userv1.Profile{UserId: id, Handle: strings.ToUpper(h)})
		}
	}
	return &userv1.BatchGetProfilesByHandleResponse{Profiles: out}, nil
}

func TestCreateWithMentions(t *testing.T) {
	svc, ctx := newSvc(t)
	users := &fakeUsers{byHandle: map[string]int64{"alice_1": 11, "bob_b": 12}}
	svc.WithUsers(users)

	v, err := svc.Create(ctx, 1, "@alice_1 hi @nobody_x and @ALICE_1 again, @bob_b", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Mention{{11, 0, 8}, {11, 26, 34}, {12, 42, 48}}
	if !slices.Equal(v.Mentions(), want) {
		t.Fatalf("mentions = %v, want %v", v.Mentions(), want)
	}
	got, _ := svc.Get(ctx, 0, v.ID)
	if !slices.Equal(got.Mentions(), want) {
		t.Errorf("stored mentions = %v", got.Mentions())
	}
	var payload []byte
	_ = svc.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.TweetCreated'`).Scan(&payload)
	var ev eventsv1.TweetCreated
	_ = proto.Unmarshal(payload, &ev)
	if !slices.Equal(ev.GetMentionedUserIds(), []int64{11, 12}) {
		t.Errorf("event mentioned = %v", ev.GetMentionedUserIds())
	}

	// 沒有 @ 時不呼叫 user 服務
	before := users.calls
	if _, err := svc.Create(ctx, 1, "no mentions here", 0, nil); err != nil || users.calls != before {
		t.Errorf("calls = %d, err = %v", users.calls-before, err)
	}

	// 最多 10 個不同的 handle
	for i := range 12 {
		users.byHandle["user"+string(rune('a'+i))+"xx"] = int64(100 + i)
	}
	text := ""
	for i := range 12 {
		text += "@user" + string(rune('a'+i)) + "xx "
	}
	v, _ = svc.Create(ctx, 1, text, 0, nil)
	if n := len(v.Mentions()); n != MaxMentions {
		t.Errorf("mentions = %d, want %d", n, MaxMentions)
	}

	// user 服務無法使用：發文失敗（由客戶端重試），不會默默略過提及
	users.err = errors.New("down")
	if _, err := svc.Create(ctx, 1, "hi @alice_1", 0, nil); !errors.Is(err, ErrUpstream) {
		t.Errorf("err = %v, want ErrUpstream", err)
	}
}

func TestMentionsResolvedAtReadTime(t *testing.T) {
	svc, ctx := newSvc(t)
	users := &fakeUsers{byHandle: map[string]int64{"alice_1": 11}}
	svc.WithUsers(users)
	clock := time.Now()
	svc.now = func() time.Time { return clock }

	v, err := svc.Create(ctx, 1, "@alice_1 meet @later_1", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Mention{{11, 0, 8}}; !slices.Equal(v.Mentions(), want) {
		t.Fatalf("created mentions = %v, want %v", v.Mentions(), want)
	}
	q, err := svc.Post(ctx, 2, Draft{Text: "quoting, cc @later_1", QuoteOf: v.ID})
	if err != nil {
		t.Fatal(err)
	}
	rt, _ := svc.Retweet(ctx, 3, v.ID)

	// later_1 註冊、alice 改名：快取期間內仍是舊的對照，也不再查詢 user 服務
	users.byHandle["later_1"] = 20
	delete(users.byHandle, "alice_1")
	users.byHandle["alice_2"] = 11
	before := users.calls
	if got, _ := svc.Get(ctx, 0, v.ID); !slices.Equal(got.Mentions(), []Mention{{11, 0, 8}}) || users.calls != before {
		t.Errorf("within TTL: mentions = %v, calls = %d", got.Mentions(), users.calls-before)
	}

	// 過期後：整批（含轉推的原文、被引用的貼文）只查詢一次，依目前的擁有者連結
	clock = clock.Add(MentionCacheTTL + time.Second)
	before = users.calls
	vs, err := svc.BatchGet(ctx, 0, []int64{v.ID, q.ID, rt.ID})
	if err != nil || len(vs) != 3 {
		t.Fatalf("batch = %d, err = %v", len(vs), err)
	}
	if users.calls != before+1 {
		t.Errorf("calls = %d, want 1", users.calls-before)
	}
	want := []Mention{{20, 14, 22}}
	if !slices.Equal(vs[0].Mentions(), want) {
		t.Errorf("tweet mentions = %v, want %v", vs[0].Mentions(), want)
	}
	if vs[1].Quoted == nil || !slices.Equal(vs[1].Quoted.Mentions(), want) || !slices.Equal(vs[1].Mentions(), []Mention{{20, 12, 20}}) {
		t.Errorf("quote mentions = %v, quoted = %+v", vs[1].Mentions(), vs[1].Quoted)
	}
	if vs[2].Original == nil || !slices.Equal(vs[2].Original.Mentions(), want) {
		t.Errorf("retweeted original = %+v", vs[2].Original)
	}

	// 編輯時解析的結果立即反映（更新快取），不必等過期
	users.byHandle["newbie_1"] = 30
	ev, err := svc.Edit(ctx, 1, v.ID, "@later_1 and @newbie_1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Mention{{20, 0, 8}, {30, 13, 22}}; !slices.Equal(ev.Mentions(), want) {
		t.Errorf("edited mentions = %v, want %v", ev.Mentions(), want)
	}

	// user 服務無法使用：讀取照常，退回存下的結果（編輯時的）
	clock = clock.Add(MentionCacheTTL + time.Second)
	users.err = errors.New("down")
	delete(users.byHandle, "newbie_1")
	got, err := svc.Get(ctx, 0, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Mention{{20, 0, 8}, {30, 13, 22}}; !slices.Equal(got.Mentions(), want) {
		t.Errorf("fallback mentions = %v, want %v", got.Mentions(), want)
	}
}

func TestBlocks(t *testing.T) {
	svc, ctx := newSvc(t)
	a, _ := svc.Create(ctx, 1, "by 1", 0, nil)
	b, _ := svc.Create(ctx, 2, "by 2", 0, nil)
	rt, _ := svc.Retweet(ctx, 3, a.ID) // 3 轉推 1 的貼文
	if err := svc.Block(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	_ = svc.Block(ctx, 1, 2) // 冪等

	// 雙向都不能回覆、按讚、轉推
	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"2 replies to 1", func() error { _, err := svc.Create(ctx, 2, "x", a.ID, nil); return err }},
		{"1 replies to 2", func() error { _, err := svc.Create(ctx, 1, "x", b.ID, nil); return err }},
		{"2 likes 1", func() error { return svc.Like(ctx, 2, a.ID) }},
		{"2 likes 1 via retweet", func() error { return svc.Like(ctx, 2, rt.ID) }},
		{"1 likes 2", func() error { return svc.Like(ctx, 1, b.ID) }},
		{"2 retweets 1", func() error { _, err := svc.Retweet(ctx, 2, a.ID); return err }},
	} {
		if err := tc.fn(); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: err = %v, want ErrBlocked", tc.name, err)
		}
	}
	// 互相看不到對方的貼文（含轉推中的原文）；第三人不受影響
	if _, err := svc.Get(ctx, 2, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("2 gets 1's tweet: %v", err)
	}
	if vs, _ := svc.BatchGet(ctx, 2, []int64{a.ID, b.ID, rt.ID}); len(vs) != 1 || vs[0].ID != b.ID {
		t.Errorf("batch for 2 = %v", vs)
	}
	if vs, _ := svc.BatchGet(ctx, 3, []int64{a.ID, b.ID, rt.ID}); len(vs) != 3 {
		t.Errorf("batch for 3 = %d tweets", len(vs))
	}
	if _, err := svc.ListByAuthor(ctx, 2, 1, false, 0, ""); !errors.Is(err, ErrBlocked) {
		t.Errorf("2 lists 1's tweets: %v", err)
	}
	if _, err := svc.ListByAuthor(ctx, 1, 2, false, 0, ""); !errors.Is(err, ErrBlocked) {
		t.Errorf("1 lists 2's tweets: %v", err)
	}
	// 第三人貼文下的回覆：封鎖對象的回覆對 1 隱藏，其他人照常
	c, _ := svc.Create(ctx, 3, "by 3", 0, nil)
	_, _ = svc.Create(ctx, 2, "reply by 2", c.ID, nil)
	_, _ = svc.Create(ctx, 4, "reply by 4", c.ID, nil)
	if p, _ := svc.ListReplies(ctx, 1, c.ID, 0, ""); len(p.Tweets) != 1 || p.Tweets[0].AuthorID != 4 {
		t.Errorf("replies for 1 = %v", p.Tweets)
	}
	if p, _ := svc.ListReplies(ctx, 0, c.ID, 0, ""); len(p.Tweets) != 2 {
		t.Errorf("replies for anonymous = %d", len(p.Tweets))
	}

	if err := svc.Unblock(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := svc.Like(ctx, 2, a.ID); err != nil {
		t.Errorf("like after unblock: %v", err)
	}
}
