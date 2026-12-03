package service

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"

	mediav1 "github.com/twitterlike/backend/gen/twitterlike/media/v1"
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
