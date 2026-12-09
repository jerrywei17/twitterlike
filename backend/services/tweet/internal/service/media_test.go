package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

type fakeMedia struct {
	byID  map[int64]*mediav1.Media
	err   error
	calls int
}

func (f *fakeMedia) BatchGetMedia(_ context.Context, r *mediav1.BatchGetMediaRequest) (*mediav1.BatchGetMediaResponse, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var out []*mediav1.Media
	for _, id := range r.GetMediaIds() {
		if m, ok := f.byID[id]; ok {
			out = append(out, m)
		}
	}
	return &mediav1.BatchGetMediaResponse{Media: out}, nil
}

// add 加入一張 owner 的圖片；預設是剛完成的貼文圖片。
func (f *fakeMedia) add(id, owner int64, mod ...func(*mediav1.Media)) {
	m := &mediav1.Media{
		MediaId: id, OwnerId: owner,
		Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_IMAGE, State: mediav1.MediaState_MEDIA_STATE_READY,
		Url: "https://cdn.example/images/" + string(rune('0'+id%10)) + ".jpg", Width: 800, Height: 600,
		CreateTime: timestamppb.Now(),
	}
	for _, f := range mod {
		f(m)
	}
	f.byID[id] = m
}

func TestCreateWithMedia(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	for id := int64(1); id <= 6; id++ {
		media.add(id, 1)
	}

	// 只有圖片、沒有文字：空白存成空字串
	v, err := svc.Create(ctx, 1, "  ", 0, []MediaInput{{MediaID: 2, AltText: "第二張"}, {MediaID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Text != "" || len(v.Media) != 2 || v.Media[0].MediaID != 2 || v.Media[0].AltText != "第二張" || v.Media[1].MediaID != 1 || v.Media[0].Width != 800 {
		t.Fatalf("created = %q %+v", v.Text, v.Media)
	}
	got, err := svc.Get(ctx, 0, v.ID)
	if err != nil || !slices.Equal(got.Media, v.Media) {
		t.Fatalf("Get media = %+v (%v), want %+v", got.Media, err, v.Media)
	}

	var payload []byte
	_ = svc.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.TweetCreated'`).Scan(&payload)
	var ev eventsv1.TweetCreated
	_ = proto.Unmarshal(payload, &ev)
	if !slices.Equal(ev.GetMediaIds(), []int64{2, 1}) {
		t.Errorf("event media_ids = %v", ev.GetMediaIds())
	}

	// 轉推帶出原文的圖片；轉推列本身沒有
	rt, err := svc.Retweet(ctx, 3, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.BatchGet(ctx, 0, []int64{rt.ID, v.ID})
	if err != nil || len(list) != 2 || len(list[0].Media) != 0 || len(list[0].Original.Media) != 2 || len(list[1].Media) != 2 {
		t.Fatalf("BatchGet = %+v, %v", list, err)
	}

	// 沒有圖片時不呼叫 media 服務
	before := media.calls
	if _, err := svc.Create(ctx, 1, "text only", 0, nil); err != nil || media.calls != before {
		t.Errorf("text-only create: calls = %d, err = %v", media.calls-before, err)
	}

	// 刪除貼文時圖片列一併刪除（檔案由 media 服務處理 TweetDeleted 時刪除）
	if err := svc.Delete(ctx, 1, v.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM tweet_media WHERE tweet_id = $1`, v.ID).Scan(&n)
	if n != 0 {
		t.Errorf("tweet_media rows after delete = %d", n)
	}
}

func TestCreateWithMediaRejected(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	media.add(1, 1)
	media.add(2, 2) // 別人的
	media.add(3, 1, func(m *mediav1.Media) { m.Purpose = mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR })
	media.add(4, 1, func(m *mediav1.Media) { m.State = mediav1.MediaState_MEDIA_STATE_PENDING; m.Url = "" })
	media.add(5, 1, func(m *mediav1.Media) { m.CreateTime = timestamppb.New(time.Now().Add(-MaxMediaAge - time.Minute)) })
	for id := int64(10); id < 15; id++ {
		media.add(id, 1)
	}

	if _, err := svc.Create(ctx, 1, "first", 0, []MediaInput{{MediaID: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		text  string
		media []MediaInput
		want  error
	}{
		{"too many", "x", []MediaInput{{MediaID: 10}, {MediaID: 11}, {MediaID: 12}, {MediaID: 13}, {MediaID: 14}}, ErrInvalidArgument},
		{"duplicate", "x", []MediaInput{{MediaID: 10}, {MediaID: 10}}, ErrInvalidArgument},
		{"invalid id", "x", []MediaInput{{MediaID: 0}}, ErrInvalidArgument},
		{"alt too long", "x", []MediaInput{{MediaID: 10, AltText: strings.Repeat("字", MaxAltTextLen+1)}}, ErrInvalidArgument},
		{"text too long", strings.Repeat("a", MaxTextLen+1), []MediaInput{{MediaID: 10}}, ErrInvalidArgument},
		{"missing", "x", []MediaInput{{MediaID: 99}}, ErrMediaNotFound},
		{"someone else's", "x", []MediaInput{{MediaID: 2}}, ErrMediaNotFound},
		{"avatar", "x", []MediaInput{{MediaID: 3}}, ErrMediaNotUsable},
		{"pending", "x", []MediaInput{{MediaID: 4}}, ErrMediaNotUsable},
		{"too old", "x", []MediaInput{{MediaID: 5}}, ErrMediaNotUsable},
		{"already used", "x", []MediaInput{{MediaID: 10}, {MediaID: 1}}, ErrMediaNotUsable},
		{"no text, no media", " ", nil, ErrInvalidArgument},
	} {
		if _, err := svc.Create(ctx, 1, tc.text, 0, tc.media); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	// 失敗的發文沒有留下任何列（包括第一張已寫入的 10）
	var n int
	_ = svc.pool.QueryRow(ctx, `SELECT count(*) FROM tweet_media`).Scan(&n)
	if n != 1 {
		t.Errorf("tweet_media rows = %d, want 1", n)
	}
	if c := eventTypes(t, svc)["TweetCreated"]; c != 1 {
		t.Errorf("TweetCreated events = %d, want 1", c)
	}

	// media 服務無法使用
	media.err = errors.New("boom")
	if _, err := svc.Create(ctx, 1, "x", 0, []MediaInput{{MediaID: 10}}); !errors.Is(err, ErrUpstream) {
		t.Errorf("upstream down: err = %v, want ErrUpstream", err)
	}
}

func TestCreateWithVideo(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	media.add(1, 1)
	video := func(purpose mediav1.MediaPurpose) func(*mediav1.Media) {
		return func(m *mediav1.Media) {
			m.Purpose, m.Url, m.PosterUrl, m.DurationMs = purpose, "https://cdn.example/videos/x.mp4", "https://cdn.example/videos/x.jpg", 2500
		}
	}
	media.add(2, 1, video(mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_VIDEO))
	media.add(3, 1, video(mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_GIF))
	media.add(4, 1, video(mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_VIDEO), func(m *mediav1.Media) {
		m.State, m.Url = mediav1.MediaState_MEDIA_STATE_PROCESSING, ""
	})
	media.add(5, 1, func(m *mediav1.Media) { m.Purpose = mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR })

	v, err := svc.Create(ctx, 1, "影片", 0, []MediaInput{{MediaID: 2, AltText: "說明"}})
	if err != nil {
		t.Fatal(err)
	}
	want := store.TweetMedia{MediaID: 2, TweetID: v.ID, Url: "https://cdn.example/videos/x.mp4", Width: 800, Height: 600,
		AltText: "說明", Kind: KindVideo, PosterUrl: "https://cdn.example/videos/x.jpg", DurationMs: 2500}
	if got, err := svc.Get(ctx, 0, v.ID); err != nil || len(got.Media) != 1 || got.Media[0] != want {
		t.Fatalf("video media = %+v, %v", got.Media, err)
	}
	if g, err := svc.Create(ctx, 1, "GIF", 0, []MediaInput{{MediaID: 3}}); err != nil || g.Media[0].Kind != KindGIF {
		t.Fatalf("gif = %+v, %v", g.Media, err)
	}

	for _, tc := range []struct {
		name string
		in   []MediaInput
		want error
	}{
		{"video with image", []MediaInput{{MediaID: 1}, {MediaID: 2}}, ErrInvalidArgument},
		{"processing video", []MediaInput{{MediaID: 4}}, ErrMediaNotUsable},
		{"avatar", []MediaInput{{MediaID: 5}}, ErrMediaNotUsable},
	} {
		if _, err := svc.Create(ctx, 1, "x", 0, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestListMediaTab(t *testing.T) {
	svc, ctx := newSvc(t)
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	media.add(1, 1)
	media.add(2, 1)
	withImg, err := svc.Create(ctx, 1, "有圖", 0, []MediaInput{{MediaID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, 1, "沒圖", 0, nil); err != nil {
		t.Fatal(err)
	}
	reply, err := svc.Create(ctx, 1, "有圖的回覆", withImg.ID, []MediaInput{{MediaID: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Retweet(ctx, 1, withImg.ID); err != nil { // 轉推不算
		t.Fatal(err)
	}
	if err := svc.Pin(ctx, 1, withImg.ID); err != nil {
		t.Fatal(err)
	}
	p, err := svc.ListByAuthorFiltered(ctx, 0, 1, AuthorFilter{MediaOnly: true}, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, v := range p.Tweets {
		ids = append(ids, v.ID)
	}
	if !slices.Equal(ids, []int64{reply.ID, withImg.ID}) || p.Pinned != nil {
		t.Errorf("media tab = %v (pinned %v), want [%d %d] without pinned", ids, p.Pinned, reply.ID, withImg.ID)
	}
}
