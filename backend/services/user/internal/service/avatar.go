package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/services/user/internal/store"
)

var (
	// ErrMediaNotFound：媒體不存在或不是自己的。
	ErrMediaNotFound = errors.New("media not found")
	// ErrMediaNotUsable：媒體用途不符（頭像、封面）、尚未處理完成，或上傳超過 MaxMediaAge。
	ErrMediaNotUsable = errors.New("media is not usable for this purpose or not processed yet")
	// ErrUpstream：相依的服務暫時無法使用。
	ErrUpstream = errors.New("upstream unavailable")
)

// MaxMediaAge：只接受這段時間內上傳的頭像、封面。media 服務會刪除上傳超過 24 小時、
// 卻不是個人檔案正在使用的頭像與封面；這個限制確保刪除時不會剛好被設定上去。
const MaxMediaAge = 6 * time.Hour

// MediaClient 是 user 服務用到的 MediaService 方法。
type MediaClient interface {
	GetMedia(context.Context, *mediav1.GetMediaRequest) (*mediav1.GetMediaResponse, error)
}

// WithMedia 設定 media 服務 client（設定頭像時確認媒體）。
func (s *Service) WithMedia(m MediaClient) *Service {
	s.media = m
	return s
}

// SetAvatar 以自己上傳並處理完成的頭像媒體設定頭像；換掉的舊頭像由 media 服務刪除。
func (s *Service) SetAvatar(ctx context.Context, userID, mediaID int64) (store.Profile, error) {
	url, err := s.readyMediaURL(ctx, userID, mediaID, mediav1.MediaPurpose_MEDIA_PURPOSE_AVATAR)
	if err != nil {
		return store.Profile{}, err
	}
	return s.setProfileMedia(ctx, userID, avatar, mediaID, url)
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
	if s.now().Sub(m.GetCreateTime().AsTime()) > MaxMediaAge {
		return "", fmt.Errorf("%w: uploaded more than %v ago", ErrMediaNotUsable, MaxMediaAge)
	}
	return m.GetUrl(), nil
}

// SetBanner 以自己上傳並處理完成的封面圖媒體設定個人頁封面；換掉的舊封面由 media 服務刪除。
func (s *Service) SetBanner(ctx context.Context, userID, mediaID int64) (store.Profile, error) {
	url, err := s.readyMediaURL(ctx, userID, mediaID, mediav1.MediaPurpose_MEDIA_PURPOSE_PROFILE_BANNER)
	if err != nil {
		return store.Profile{}, err
	}
	return s.setProfileMedia(ctx, userID, banner, mediaID, url)
}

// RemoveBanner 移除封面；封面檔由 media 服務刪除。
func (s *Service) RemoveBanner(ctx context.Context, userID int64) (store.Profile, error) {
	return s.setProfileMedia(ctx, userID, banner, 0, "")
}

// RemoveAvatar 移除頭像；頭像檔由 media 服務刪除。
func (s *Service) RemoveAvatar(ctx context.Context, userID int64) (store.Profile, error) {
	return s.setProfileMedia(ctx, userID, avatar, 0, "")
}

type slot int

const (
	avatar slot = iota
	banner
)

// setProfileMedia 把頭像或封面換成 mediaID（0 表示移除），並在同一交易中以 outbox 釋出原本的媒體。
// 已釋出的媒體（檔案將被刪除）不能再設定：視為不存在。
func (s *Service) setProfileMedia(ctx context.Context, userID int64, which slot, mediaID int64, url string) (store.Profile, error) {
	var p store.Profile
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockProfileMedia(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProfileNotReady
		}
		if err != nil {
			return fmt.Errorf("lock profile: %w", err)
		}
		if mediaID != 0 {
			released, err := q.IsReleasedMedia(ctx, mediaID)
			if err != nil {
				return fmt.Errorf("check released media: %w", err)
			}
			if released {
				return ErrMediaNotFound
			}
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		id := pgtype.Int8{Int64: mediaID, Valid: mediaID != 0}
		old := cur.AvatarMediaID
		if which == avatar {
			p, err = q.SetAvatar(ctx, store.SetAvatarParams{UserID: userID, AvatarUrl: url, MediaID: id, UpdatedAt: now})
		} else {
			old = cur.BannerMediaID
			p, err = q.SetBanner(ctx, store.SetBannerParams{UserID: userID, BannerUrl: url, MediaID: id, UpdatedAt: now})
		}
		if err != nil {
			return fmt.Errorf("set profile media: %w", err)
		}
		if !old.Valid || old.Int64 == mediaID {
			return nil
		}
		return s.releaseMedia(ctx, tx, userID, old.Int64, now)
	})
	return p, err
}

// releaseMedia 記錄媒體已不再使用，並發出 ProfileMediaReleased 讓 media 服務刪除檔案。
func (s *Service) releaseMedia(ctx context.Context, tx pgx.Tx, userID, mediaID int64, now time.Time) error {
	if err := store.New(tx).InsertReleasedMedia(ctx, store.InsertReleasedMediaParams{MediaID: mediaID, UserID: userID}); err != nil {
		return fmt.Errorf("insert released media: %w", err)
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, outbox.Message{
		ID:    eventID,
		Topic: TopicUserEvents,
		Key:   []byte(strconv.FormatInt(userID, 10)),
		Event: &eventsv1.ProfileMediaReleased{
			EventId: eventID, UserId: userID, MediaId: mediaID, CreateTime: timestamppb.New(now),
		},
	})
}
