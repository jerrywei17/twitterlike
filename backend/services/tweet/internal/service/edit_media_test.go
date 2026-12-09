package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

func mediaIDs(ms []store.TweetMedia) []int64 {
	out := []int64{}
	for _, m := range ms {
		out = append(out, m.MediaID)
	}
	return out
}

func TestEditMedia(t *testing.T) {
	svc, ctx := newSvc(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.WithUsers(&fakeUsers{byHandle: map[string]int64{"alice_1": 11}})
	media := &fakeMedia{byID: map[int64]*mediav1.Media{}}
	svc.WithMedia(media)
	for id := int64(1); id <= 8; id++ {
		media.add(id, 1)
	}
	media.add(9, 2)
	media.add(20, 1, func(m *mediav1.Media) { m.Purpose = mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_VIDEO })

	v, err := svc.Create(ctx, 1, "pics @alice_1", 0, []MediaInput{{MediaID: 1}, {MediaID: 2}, {MediaID: 3}})
	if err != nil {
		t.Fatal(err)
	}
	edit := func(text string, in ...MediaInput) (View, error) {
		return svc.EditTweet(ctx, 1, v.ID, text, &in)
	}
	in := func(ids ...int64) []MediaInput {
		out := make([]MediaInput, len(ids))
		for i, id := range ids {
			out[i] = MediaInput{MediaID: id}
		}
		return out
	}

	// 只改替代文字：不算一次編輯，也不發事件
	e, err := edit("pics @alice_1", MediaInput{MediaID: 1, AltText: "第一張"}, MediaInput{MediaID: 2}, MediaInput{MediaID: 3})
	if err != nil || e.EditCount != 0 || e.Media[0].AltText != "第一張" || len(editedEvents(t, svc)) != 0 {
		t.Fatalf("alt only = %+v, %v", e.Media, err)
	}

	// 不合規定
	for name, tc := range map[string]struct {
		in   []MediaInput
		want error
	}{
		"reorder":         {in(2, 1, 3), ErrInvalidArgument},
		"new before kept": {in(4, 1), ErrInvalidArgument},
		"too many":        {in(1, 2, 3, 4, 5), ErrInvalidArgument},
		"video and image": {in(1, 20), ErrInvalidArgument},
		"not mine":        {in(1, 9), ErrMediaNotFound},
		"duplicate":       {in(1, 1), ErrInvalidArgument},
	} {
		if _, err := edit("pics", tc.in...); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}

	// 移除 2、加入 4（文字不變也算一次編輯）
	e, err = edit("pics @alice_1", MediaInput{MediaID: 1, AltText: "第一張"}, MediaInput{MediaID: 3}, MediaInput{MediaID: 4, AltText: "新的"})
	if err != nil {
		t.Fatal(err)
	}
	if e.EditCount != 1 || !slices.Equal(mediaIDs(e.Media), []int64{1, 3, 4}) || e.Media[2].AltText != "新的" {
		t.Fatalf("after media edit = %d %v", e.EditCount, mediaIDs(e.Media))
	}
	evs := editedEvents(t, svc)
	if len(evs) != 1 || !slices.Equal(evs[0].GetAddedMediaIds(), []int64{4}) || len(evs[0].GetRemovedMentionedUserIds()) != 0 {
		t.Errorf("event = %v", evs)
	}
	// 移除的媒體不能再加回來（屬於這則貼文的編輯紀錄）
	if _, err := edit("pics", in(1, 3, 4, 2)...); !errors.Is(err, ErrMediaNotUsable) {
		t.Errorf("re-add removed: err = %v", err)
	}

	// 只改文字（媒體不變）：移除的提及
	if e, err = svc.Edit(ctx, 1, v.ID, "pics"); err != nil || !slices.Equal(mediaIDs(e.Media), []int64{1, 3, 4}) {
		t.Fatalf("text edit = %v, %v", mediaIDs(e.Media), err)
	}
	if evs := editedEvents(t, svc); !slices.Equal(evs[len(evs)-1].GetRemovedMentionedUserIds(), []int64{11}) || len(evs[len(evs)-1].GetAddedMediaIds()) != 0 {
		t.Errorf("text edit event = %v", evs[len(evs)-1])
	}

	// 全部移除：文字不能是空白
	if _, err := edit("  "); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("no text no media: err = %v", err)
	}
	if e, err = edit("pics"); err != nil || len(e.Media) != 0 || e.EditCount != 3 {
		t.Fatalf("remove all = %+v, %v", e.Media, err)
	}

	// 編輯紀錄：每個版本的媒體
	vs, err := svc.ListEdits(ctx, 0, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		text  string
		media []int64
	}{
		{"pics", []int64{}},
		{"pics", []int64{1, 3, 4}},
		{"pics @alice_1", []int64{1, 3, 4}},
		{"pics @alice_1", []int64{1, 2, 3}},
	}
	if len(vs) != len(want) {
		t.Fatalf("versions = %d", len(vs))
	}
	for i, w := range want {
		if vs[i].Text != w.text || !slices.Equal(mediaIDs(vs[i].Media), w.media) {
			t.Errorf("version %d = %q %v, want %q %v", i, vs[i].Text, mediaIDs(vs[i].Media), w.text, w.media)
		}
	}
	if vs[3].Media[0].AltText != "第一張" {
		t.Errorf("old version alt = %q", vs[3].Media[0].AltText)
	}

	// 「媒體」分頁不再列出這則
	p, err := svc.ListByAuthorFiltered(ctx, 0, 1, AuthorFilter{MediaOnly: true}, 0, "")
	if err != nil || len(p.Tweets) != 0 {
		t.Errorf("media tab = %d tweets, %v", len(p.Tweets), err)
	}

	// 有投票的貼文不能加入媒體
	poll, err := svc.Post(ctx, 1, Draft{Text: "q", Poll: &PollInput{Options: []string{"a", "b"}, DurationMinutes: 60}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditTweet(ctx, 1, poll.ID, "q", &[]MediaInput{{MediaID: 5}}); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("media on poll: err = %v", err)
	}
}
