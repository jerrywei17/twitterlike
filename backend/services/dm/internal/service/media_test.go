package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

type fakeMedia struct {
	mu    sync.Mutex
	items map[int64]*mediav1.Media
	err   error
}

func (f *fakeMedia) add(id, owner int64, purpose mediav1.MediaPurpose, state mediav1.MediaState, created time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.items == nil {
		f.items = map[int64]*mediav1.Media{}
	}
	f.items[id] = &mediav1.Media{
		MediaId: id, OwnerId: owner, Purpose: purpose, State: state, Width: 300, Height: 200,
		Url: "https://media.test/dm/signed-" + string(rune('a'+id%26)), CreateTime: timestamppb.New(created),
	}
}

func (f *fakeMedia) BatchGetMedia(_ context.Context, r *mediav1.BatchGetMediaRequest) (*mediav1.BatchGetMediaResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := &mediav1.BatchGetMediaResponse{}
	for _, id := range r.GetMediaIds() {
		if m, ok := f.items[id]; ok {
			out.Media = append(out.Media, m)
		}
	}
	return out, nil
}

func TestSendWithMedia(t *testing.T) {
	svc, g, pool := newTest(t)
	ctx := context.Background()
	media := &fakeMedia{}
	svc.WithMedia(media)
	g.set(&g.follows, 2, 1, true) // 2 追蹤 1：1 可以傳給 2
	now := time.Now()
	const dm, ready = mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE, mediav1.MediaState_MEDIA_STATE_READY
	for id := int64(1); id <= 6; id++ {
		media.add(id, 1, dm, ready, now)
	}
	media.add(20, 9, dm, ready, now)                                             // 別人的
	media.add(21, 1, mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_IMAGE, ready, now) // 貼文圖片
	media.add(22, 1, dm, mediav1.MediaState_MEDIA_STATE_PENDING, now)            // 未完成
	media.add(23, 1, dm, ready, now.Add(-MaxMediaAge-time.Minute))               // 太舊

	// 只有圖片、沒有文字
	m, err := svc.Send(ctx, 1, 2, "", []MediaInput{{MediaID: 1, AltText: "一隻貓"}, {MediaID: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Media) != 2 || m.Media[0].MediaID != 1 || m.Media[0].AltText != "一隻貓" || m.Media[0].URL == "" || m.Media[1].Width != 300 {
		t.Fatalf("sent media = %+v", m.Media)
	}

	for _, tc := range []struct {
		name string
		text string
		in   []MediaInput
		want error
	}{
		{"empty text, no media", " ", nil, ErrInvalidArgument},
		{"too many", "x", []MediaInput{{MediaID: 3}, {MediaID: 4}, {MediaID: 5}, {MediaID: 6}, {MediaID: 7}}, ErrInvalidArgument},
		{"duplicate", "x", []MediaInput{{MediaID: 3}, {MediaID: 3}}, ErrInvalidArgument},
		{"not mine", "x", []MediaInput{{MediaID: 20}}, ErrMediaNotUsable},
		{"missing", "x", []MediaInput{{MediaID: 99}}, ErrMediaNotUsable},
		{"tweet image", "x", []MediaInput{{MediaID: 21}}, ErrMediaNotUsable},
		{"pending", "x", []MediaInput{{MediaID: 22}}, ErrMediaNotUsable},
		{"too old", "x", []MediaInput{{MediaID: 23}}, ErrMediaNotUsable},
		{"already used", "x", []MediaInput{{MediaID: 3}, {MediaID: 1}}, ErrMediaNotUsable},
	} {
		if _, err := svc.Send(ctx, 1, 2, tc.text, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	// 失敗的傳送不留下訊息，媒體 3 仍可使用
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM messages`).Scan(&n)
	if n != 1 {
		t.Errorf("messages = %d, want 1", n)
	}
	if _, err := svc.Send(ctx, 1, 2, "第二則", []MediaInput{{MediaID: 3}}); err != nil {
		t.Fatal(err)
	}

	// 讀取：雙方都看得到圖片（含網址）；對話列表的最後一則也有
	p, err := svc.Messages(ctx, 2, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Messages) != 2 || len(p.Messages[0].Media) != 1 || p.Messages[0].Media[0].MediaID != 3 ||
		len(p.Messages[1].Media) != 2 || p.Messages[1].Media[0].AltText != "一隻貓" || p.Messages[1].Media[1].URL == "" {
		t.Fatalf("messages = %+v", p.Messages)
	}
	c, err := svc.Conversations(ctx, 2, false, 0, "")
	if err != nil || len(c.Conversations) != 1 || len(c.Conversations[0].LastMessage.Media) != 1 {
		t.Fatalf("conversations = %+v, %v", c, err)
	}

	// media 服務無法使用：訊息照常回傳，網址為空
	media.err = errors.New("down")
	p, err = svc.Messages(ctx, 1, 2, 0, "")
	if err != nil || len(p.Messages[1].Media) != 2 || p.Messages[1].Media[0].URL != "" || p.Messages[1].Media[0].Width != 300 {
		t.Fatalf("media down: %+v, %v", p.Messages, err)
	}

	// 每則訊息發出 DirectMessageSent（含媒體）
	rows, err := pool.Query(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.DirectMessageSent' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var evs []*eventsv1.DirectMessageSent
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		ev := &eventsv1.DirectMessageSent{}
		if err := proto.Unmarshal(b, ev); err != nil {
			t.Fatal(err)
		}
		evs = append(evs, ev)
	}
	if len(evs) != 2 || evs[0].GetMessageId() != m.ID || evs[0].GetSenderId() != 1 || evs[0].GetRecipientId() != 2 ||
		!slices.Equal(evs[0].GetMediaIds(), []int64{1, 2}) || !slices.Equal(evs[1].GetMediaIds(), []int64{3}) {
		t.Errorf("events = %v", evs)
	}
}
