package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	mediav1 "github.com/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/twitterlike/backend/services/user/internal/store"
)

var (
	// ErrMediaNotFound：媒體不存在或不是自己的。
	ErrMediaNotFound = errors.New("media not found")
	// ErrMediaNotUsable：媒體用途不符（頭像、封面）或尚未處理完成。
	ErrMediaNotUsable = errors.New("media is not usable for this purpose or not processed yet")
	// ErrUpstream：相依的服務暫時無法使用。
	ErrUpstream = errors.New("upstream unavailable")
)

// MediaClient 是 user 服務用到的 MediaService 方法。
type MediaClient interface {
	GetMedia(context.Context, *mediav1.GetMediaRequest) (*mediav1.GetMediaResponse, error)
}

// WithMedia 設定 media 服務 client（設定頭像時確認媒體）。
func (s *Service) WithMedia(m MediaClient) *Service {
	s.media = m
	return s
}

// SetAvatar 以自己上傳並處理完成的頭像媒體設定頭像。
func (s *Service) SetAvatar(ctx context.Context, userID, mediaID int64) (store.Profile, error) {
	url, err := s.readyMediaURL(ctx, userID, mediaID, mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR)
	if err != nil {
		return store.Profile{}, err
	}
	return s.setAvatarURL(ctx, userID, url)
}

// readyMediaURL 確認媒體是 userID 自己上傳、用途相符且已處理完成，回傳公開網址。
func (s *Service) readyMediaURL(ctx context.Context, userID, mediaID int64, purpose mediav1.MediaPurpose) (string, error) {
	if mediaID <= 0 {
		return "", fmt.Errorf("%w: media_id is required", ErrInvalidArgument)
	}
	if s.media == nil {
		return "", fmt.Errorf("%w: media service not configured", ErrUpstream)
	}
	res, err := s.media.GetMedia(ctx, &mediav1.GetMediaRequest{MediaId: mediaID})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return "", ErrMediaNotFound
	}
	if err != nil {
		return "", fmt.Errorf("%w: get media: %w", ErrUpstream, err)
	}
	m := res.GetMedia()
	if m.GetOwnerId() != userID {
		return "", ErrMediaNotFound
	}
	if m.GetPurpose() != purpose || m.GetState() != mediav1.MediaState_MEDIA_STATE_READY || m.GetUrl() == "" {
		return "", ErrMediaNotUsable
	}
	return m.GetUrl(), nil
}

// SetBanner 以自己上傳並處理完成的封面圖媒體設定個人頁封面。
func (s *Service) SetBanner(ctx context.Context, userID, mediaID int64) (store.Profile, error) {
	url, err := s.readyMediaURL(ctx, userID, mediaID, mediav1.MediaPurpose_MEDIA_PURPOSE_PROFILE_BANNER)
	if err != nil {
		return store.Profile{}, err
	}
	return s.setBannerURL(ctx, userID, url)
}

// RemoveBanner 移除封面。
func (s *Service) RemoveBanner(ctx context.Context, userID int64) (store.Profile, error) {
	return s.setBannerURL(ctx, userID, "")
}

func (s *Service) setBannerURL(ctx context.Context, userID int64, url string) (store.Profile, error) {
	p, err := store.New(s.pool).SetBanner(ctx, store.SetBannerParams{
		UserID: userID, BannerUrl: url, UpdatedAt: s.now().UTC().Truncate(time.Microsecond),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Profile{}, ErrProfileNotReady
	}
	if err != nil {
		return store.Profile{}, fmt.Errorf("set banner: %w", err)
	}
	return p, nil
}

// RemoveAvatar 移除頭像。
func (s *Service) RemoveAvatar(ctx context.Context, userID int64) (store.Profile, error) {
	return s.setAvatarURL(ctx, userID, "")
}

func (s *Service) setAvatarURL(ctx context.Context, userID int64, url string) (store.Profile, error) {
	p, err := store.New(s.pool).SetAvatar(ctx, store.SetAvatarParams{
		UserID: userID, AvatarUrl: url, UpdatedAt: s.now().UTC().Truncate(time.Microsecond),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Profile{}, ErrProfileNotReady
	}
	if err != nil {
		return store.Profile{}, fmt.Errorf("set avatar: %w", err)
	}
	return p, nil
}
