package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
)

type fakeProfiles map[int64]*userv1.Profile

func (f fakeProfiles) BatchGetProfiles(_ context.Context, r *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error) {
	var out []*userv1.Profile
	for _, id := range r.GetUserIds() {
		if p, ok := f[id]; ok {
			out = append(out, p)
		}
	}
	return &userv1.BatchGetProfilesResponse{Profiles: out}, nil
}

func TestProfileMediaID(t *testing.T) {
	for url, want := range map[string]int64{
		"http://localhost:9000/media/avatars/123.jpg": 123,
		"https://cdn.example/banners/9.jpg":           9,
		"https://lh3.googleusercontent.com/a/x=s96-c": 0,
		"https://cdn.example/images/5.jpg":            0,
		"":                                            0,
	} {
		if got, _ := profileMediaID(url); got != want {
			t.Errorf("profileMediaID(%q) = %d, want %d", url, got, want)
		}
	}
}

func TestSweepUnusedProfileMedia(t *testing.T) {
	svc, ctx, _ := setup(t)
	upload := func(owner int64, purpose int16, w, h int) store.Media {
		t.Helper()
		up, err := svc.CreateUpload(ctx, owner, purpose)
		if err != nil {
			t.Fatal(err)
		}
		post(t, up, photo(t, w, h))
		m, err := svc.CompleteUpload(ctx, owner, up.Media.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	usedAvatar := upload(1, PurposeAvatar, 50, 50)
	unusedAvatar := upload(1, PurposeAvatar, 50, 50) // 上傳後沒有設定，或已被換掉
	usedBanner := upload(1, PurposeBanner, 300, 100)
	unusedBanner := upload(1, PurposeBanner, 300, 100)
	noProfile := upload(3, PurposeAvatar, 50, 50) // 擁有者的個人檔案不存在
	image := readyImage(t, svc, ctx, 1, 50, 50)   // 貼文圖片不在此清除
	// 網址前綴與 media 設定的不同（例如換過 CDN）：只比對結尾
	svc.WithProfiles(fakeProfiles{1: {
		UserId:    1,
		AvatarUrl: fmt.Sprintf("https://old-cdn.example/avatars/%d.jpg", usedAvatar.ID),
		BannerUrl: fmt.Sprintf("https://old-cdn.example/banners/%d.jpg", usedBanner.ID),
	}})

	// 還沒超過保留期：不動
	if r, err := svc.SweepUnusedProfileMedia(ctx, time.Hour); err != nil || r != (ProfileSweep{}) {
		t.Fatalf("sweep fresh = %+v, %v", r, err)
	}
	svc.now = func() time.Time { return time.Now().Add(2 * time.Hour) }

	r, err := svc.SweepUnusedProfileMedia(ctx, time.Hour)
	if err != nil || r != (ProfileSweep{Confirmed: 2, Deleted: 2, Skipped: 1}) {
		t.Fatalf("sweep = %+v, %v; want 2 confirmed, 2 deleted, 1 skipped", r, err)
	}
	for _, m := range []store.Media{unusedAvatar, unusedBanner} {
		if _, err := svc.Get(ctx, m.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("unused media %d: err = %v", m.ID, err)
		}
		if code := publicStatus(t, svc.URL(m)); code == http.StatusOK {
			t.Errorf("unused media %d still served", m.ID)
		}
	}
	for _, m := range []store.Media{usedAvatar, usedBanner, noProfile, image} {
		if code := publicStatus(t, svc.URL(m)); code != http.StatusOK {
			t.Errorf("media %d GET = %d, want 200", m.ID, code)
		}
	}
	// 確認過的不再檢查：之後即使不在個人檔案上（理應由 ProfileMediaReleased 刪除）也不會被這裡刪
	svc.WithProfiles(fakeProfiles{1: {UserId: 1}})
	if r, err := svc.SweepUnusedProfileMedia(ctx, time.Hour); err != nil || r != (ProfileSweep{Skipped: 1}) {
		t.Errorf("second sweep = %+v, %v; want only the skipped one", r, err)
	}
}
