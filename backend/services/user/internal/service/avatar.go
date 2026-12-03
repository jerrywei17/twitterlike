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
	// ErrMediaNotUsable：媒體用途不是頭像或尚未處理完成。
	ErrMediaNotUsable = errors.New("media is not a processed avatar")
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
	if mediaID <= 0 {
		return store.Profile{}, fmt.Errorf("%w: media_id is required", ErrInvalidArgument)
	}
	if s.media == nil {
		return store.Profile{}, fmt.Errorf("%w: media service not configured", ErrUpstream)
	}
	res, err := s.media.GetMedia(ctx, &mediav1.GetMediaRequest{MediaId: mediaID})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return store.Profile{}, ErrMediaNotFound
	}
	if err != nil {
		return store.Profile{}, fmt.Errorf("%w: get media: %w", ErrUpstream, err)
	}
	m := res.GetMedia()
	if m.GetOwnerId() != userID {
		return store.Profile{}, ErrMediaNotFound
	}
	if m.GetPurpose() != mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR || m.GetState() != mediav1.MediaState_MEDIA_STATE_READY || m.GetUrl() == "" {
		return store.Profile{}, ErrMediaNotUsable
	}
	return s.setAvatarURL(ctx, userID, m.GetUrl())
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
