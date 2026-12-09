package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
)

type fakeMedia map[int64]*mediav1.Media

func (f fakeMedia) GetMedia(_ context.Context, req *mediav1.GetMediaRequest) (*mediav1.GetMediaResponse, error) {
	if req.GetMediaId() == 999 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("down"))
	}
	m, ok := f[req.GetMediaId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("not found"))
	}
	if m.CreateTime == nil { // 沒指定時當作剛上傳
		m = proto.CloneOf(m)
		m.CreateTime = timestamppb.Now()
	}
	return &mediav1.GetMediaResponse{Media: m}, nil
}

func TestSetAvatar(t *testing.T) {
	svc, ctx := setup(t)
	const url = "https://cdn.example/avatars/10.jpg"
	ready := func(id, owner int64) *mediav1.Media {
		return &mediav1.Media{
			MediaId: id, OwnerId: owner, Url: "https://cdn.example/avatars/x.jpg",
			Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR, State: mediav1.MediaState_MEDIA_STATE_READY,
		}
	}
	media := fakeMedia{
		10: ready(10, 1),
		11: ready(11, 2), // bob 的
		12: {MediaId: 12, OwnerId: 1, Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR, State: mediav1.MediaState_MEDIA_STATE_PENDING},
		13: {MediaId: 13, OwnerId: 1, Url: url, State: mediav1.MediaState_MEDIA_STATE_READY}, // 用途不是頭像
		14: { // 上傳超過 MaxMediaAge
			MediaId: 14, OwnerId: 1, Url: url, Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR, State: mediav1.MediaState_MEDIA_STATE_READY,
			CreateTime: timestamppb.New(time.Now().Add(-MaxMediaAge - time.Minute)),
		},
	}
	media[10].Url = url
	svc.WithMedia(media)

	for _, c := range []struct {
		id   int64
		want error
	}{
		{0, ErrInvalidArgument},
		{404, ErrMediaNotFound},
		{11, ErrMediaNotFound},
		{12, ErrMediaNotUsable},
		{13, ErrMediaNotUsable},
		{14, ErrMediaNotUsable},
		{999, ErrUpstream},
	} {
		if _, err := svc.SetAvatar(ctx, 1, c.id); !errors.Is(err, c.want) {
			t.Errorf("SetAvatar(media %d) err = %v, want %v", c.id, err, c.want)
		}
	}
	if p, _ := svc.Get(ctx, 1); p.AvatarUrl != "" {
		t.Fatalf("avatar changed by a failed call: %q", p.AvatarUrl)
	}

	p, err := svc.SetAvatar(ctx, 1, 10)
	if err != nil || p.AvatarUrl != url {
		t.Fatalf("SetAvatar = %q, %v", p.AvatarUrl, err)
	}
	if got, _ := svc.Get(ctx, 1); got.AvatarUrl != url {
		t.Errorf("stored avatar = %q", got.AvatarUrl)
	}
	p, err = svc.RemoveAvatar(ctx, 1)
	if err != nil || p.AvatarUrl != "" {
		t.Fatalf("RemoveAvatar = %q, %v", p.AvatarUrl, err)
	}
	// 還沒有個人檔案的使用者
	media[20] = ready(20, 3)
	if _, err := svc.SetAvatar(ctx, 3, 20); !errors.Is(err, ErrProfileNotReady) {
		t.Errorf("SetAvatar without profile: err = %v, want ErrProfileNotReady", err)
	}
}

func TestSetBanner(t *testing.T) {
	svc, ctx := setup(t)
	const url = "https://cdn.example/banners/30.jpg"
	svc.WithMedia(fakeMedia{
		30: {MediaId: 30, OwnerId: 1, Url: url, Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_PROFILE_BANNER, State: mediav1.MediaState_MEDIA_STATE_READY},
		31: {MediaId: 31, OwnerId: 1, Url: url, Purpose: mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR, State: mediav1.MediaState_MEDIA_STATE_READY},
	})
	if _, err := svc.SetBanner(ctx, 1, 31); !errors.Is(err, ErrMediaNotUsable) {
		t.Errorf("avatar media as banner: err = %v", err)
	}
	p, err := svc.SetBanner(ctx, 1, 30)
	if err != nil || p.BannerUrl != url {
		t.Fatalf("SetBanner = %q, %v", p.BannerUrl, err)
	}
	if p, err = svc.RemoveBanner(ctx, 1); err != nil || p.BannerUrl != "" {
		t.Fatalf("RemoveBanner = %q, %v", p.BannerUrl, err)
	}
}

// releasedEvents 回傳 outbox 中 ProfileMediaReleased 的 (user_id, media_id)，依事件順序。
func releasedEvents(t *testing.T, svc *Service) [][2]int64 {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(),
		`SELECT topic, payload FROM outbox WHERE event_type = $1 ORDER BY id`,
		string(proto.MessageName(&eventsv1.ProfileMediaReleased{})))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got [][2]int64
	for rows.Next() {
		var topic string
		var payload []byte
		if err := rows.Scan(&topic, &payload); err != nil {
			t.Fatal(err)
		}
		if topic != TopicUserEvents {
			t.Errorf("topic = %q", topic)
		}
		var ev eventsv1.ProfileMediaReleased
		if err := proto.Unmarshal(payload, &ev); err != nil {
			t.Fatal(err)
		}
		got = append(got, [2]int64{ev.GetUserId(), ev.GetMediaId()})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestReplacedProfileMediaReleased(t *testing.T) {
	svc, ctx := setup(t)
	media := fakeMedia{}
	add := func(id int64, purpose mediav1.MediaPurpose) {
		media[id] = &mediav1.Media{
			MediaId: id, OwnerId: 1, Purpose: purpose, State: mediav1.MediaState_MEDIA_STATE_READY,
			Url: fmt.Sprintf("https://cdn.example/m/%d.jpg", id),
		}
	}
	for _, id := range []int64{10, 11} {
		add(id, mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR)
	}
	for _, id := range []int64{20, 21} {
		add(id, mediav1.MediaPurpose_MEDIA_PURPOSE_PROFILE_BANNER)
	}
	svc.WithMedia(media)
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(svc.SetAvatar(ctx, 1, 10)) // 原本沒有頭像：不釋出
	must(svc.SetAvatar(ctx, 1, 10)) // 設定成同一個：不釋出
	must(svc.SetAvatar(ctx, 1, 11)) // 換掉 10
	must(svc.SetBanner(ctx, 1, 20))
	must(svc.SetBanner(ctx, 1, 21)) // 換掉 20
	must(svc.RemoveAvatar(ctx, 1))  // 移除 11
	must(svc.RemoveAvatar(ctx, 1))  // 已沒有頭像：不釋出
	must(svc.RemoveBanner(ctx, 1))  // 移除 21

	want := [][2]int64{{1, 10}, {1, 20}, {1, 11}, {1, 21}}
	if got := releasedEvents(t, svc); !slices.Equal(got, want) {
		t.Errorf("released = %v, want %v", got, want)
	}
	// 已釋出（檔案將被刪除）的媒體不能再設定回來
	if _, err := svc.SetAvatar(ctx, 1, 10); !errors.Is(err, ErrMediaNotFound) {
		t.Errorf("SetAvatar(released) err = %v, want ErrMediaNotFound", err)
	}
	if _, err := svc.SetBanner(ctx, 1, 21); !errors.Is(err, ErrMediaNotFound) {
		t.Errorf("SetBanner(released) err = %v, want ErrMediaNotFound", err)
	}
}

func TestExternalAvatarNotReleased(t *testing.T) {
	svc, ctx := setup(t)
	// 註冊時帶入的外部頭像（Google）沒有媒體 ID
	if _, err := svc.pool.Exec(ctx, `UPDATE profiles SET avatar_url = 'https://lh3.googleusercontent.com/a/x' WHERE user_id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RemoveAvatar(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if got := releasedEvents(t, svc); len(got) != 0 {
		t.Errorf("released = %v, want none", got)
	}
}
