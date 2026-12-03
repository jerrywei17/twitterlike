// Package service 是 media 服務的業務邏輯：建立上傳、處理上傳完成的檔案、清除資料。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/twitterlike/backend/libs/idgen"
	"github.com/twitterlike/backend/libs/tombstone"
	"github.com/twitterlike/backend/services/media/internal/imaging"
	"github.com/twitterlike/backend/services/media/internal/storage"
	"github.com/twitterlike/backend/services/media/internal/store"
)

// 對應 media.v1.MediaPurpose 與 MediaState。
const (
	PurposeAvatar int16 = 1

	StatePending int16 = 1
	StateReady   int16 = 2
)

const (
	AvatarSize = 400

	// 物件 key 的前綴：uploads/ 是客戶端上傳的原檔（私有，1 天後由 lifecycle 刪除），avatars/ 是處理後的公開檔。
	UploadPrefix = "uploads/"
	AvatarPrefix = "avatars/"

	purgeBatchSize = 500
	// 同時處理的圖片數；每張最多解碼 imaging.MaxPixels 像素，用來限制記憶體用量。
	maxConcurrentProcessing = 2
)

var (
	ErrNotFound        = errors.New("media not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotUploaded     = errors.New("file has not been uploaded or the upload has expired")
	ErrUserDeleted     = tombstone.ErrUserDeleted
)

type Config struct {
	// 公開檔的網址前綴（CDN 或 bucket 的公開位址），例如 http://localhost:9000/media。
	PublicBaseURL  string        `env:"MEDIA_PUBLIC_BASE_URL,required"`
	MaxUploadBytes int64         `env:"MEDIA_MAX_UPLOAD_BYTES" envDefault:"5242880"`
	UploadTTL      time.Duration `env:"MEDIA_UPLOAD_TTL" envDefault:"15m"`
}

type Service struct {
	pool  *pgxpool.Pool
	ids   *idgen.Generator
	store *storage.Storage
	cfg   Config
	sem   chan struct{}
	now   func() time.Time
}

func New(pool *pgxpool.Pool, ids *idgen.Generator, st *storage.Storage, cfg Config) *Service {
	cfg.PublicBaseURL = strings.TrimRight(cfg.PublicBaseURL, "/")
	return &Service{
		pool: pool, ids: ids, store: st, cfg: cfg,
		sem: make(chan struct{}, maxConcurrentProcessing),
		now: time.Now,
	}
}

// Upload 是 CreateUpload 的結果。
type Upload struct {
	Media    store.Media
	URL      string
	Fields   map[string]string
	MaxBytes int64
	Expires  time.Time
}

// CreateUpload 建立一筆 PENDING 的媒體，並簽出客戶端直傳用的表單。
func (s *Service) CreateUpload(ctx context.Context, ownerID int64, purpose int16) (Upload, error) {
	if purpose != PurposeAvatar {
		return Upload{}, fmt.Errorf("%w: unsupported purpose", ErrInvalidArgument)
	}
	id, err := s.ids.Next()
	if err != nil {
		return Upload{}, fmt.Errorf("next id: %w", err)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	m := store.Media{ID: id, OwnerID: ownerID, Purpose: purpose, State: StatePending, CreatedAt: now}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, ownerID); err != nil {
			return err
		}
		return store.New(tx).CreateMedia(ctx, store.CreateMediaParams{ID: id, OwnerID: ownerID, Purpose: purpose, CreatedAt: now})
	})
	if err != nil {
		return Upload{}, err
	}
	expires := now.Add(s.cfg.UploadTTL)
	up, err := s.store.PresignPost(ctx, uploadKey(id), s.cfg.MaxUploadBytes, expires)
	if err != nil {
		return Upload{}, err
	}
	return Upload{Media: m, URL: up.URL, Fields: up.Fields, MaxBytes: s.cfg.MaxUploadBytes, Expires: expires}, nil
}

// CompleteUpload 處理已上傳的原檔並把媒體標成 READY。已經 READY 時直接回傳（冪等）。
func (s *Service) CompleteUpload(ctx context.Context, ownerID, id int64) (store.Media, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return store.Media{}, err
	}
	if m.OwnerID != ownerID {
		return store.Media{}, ErrNotFound
	}
	if m.State == StateReady {
		return m, nil
	}

	data, err := s.store.Get(ctx, uploadKey(id), s.cfg.MaxUploadBytes)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return store.Media{}, ErrNotUploaded
	case errors.Is(err, storage.ErrTooLarge):
		return store.Media{}, fmt.Errorf("%w: file is larger than %d bytes", ErrInvalidArgument, s.cfg.MaxUploadBytes)
	case err != nil:
		return store.Media{}, fmt.Errorf("get upload: %w", err)
	}

	out, err := s.process(ctx, data)
	if err != nil {
		return store.Media{}, err
	}
	key := publicKey(m)
	if err := s.store.Put(ctx, key, out, "image/jpeg", "public, max-age=31536000, immutable"); err != nil {
		return store.Media{}, err
	}

	var ready store.Media
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, ownerID); err != nil {
			return err
		}
		ready, err = store.New(tx).MarkReady(ctx, store.MarkReadyParams{
			ID: id, Width: AvatarSize, Height: AvatarSize,
			ReadyAt: timestamptz(s.now()),
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// 並行的 CompleteUpload 已完成，或逾期被清除。
		if cur, gerr := s.Get(ctx, id); gerr == nil && cur.State == StateReady {
			return cur, nil
		}
		s.removeBestEffort(ctx, key)
		return store.Media{}, ErrNotUploaded
	}
	if err != nil {
		if errors.Is(err, ErrUserDeleted) {
			s.removeBestEffort(ctx, key) // 帳號已刪除：清除期間可能已經列舉過，自己收拾
		}
		return store.Media{}, err
	}
	s.removeBestEffort(ctx, uploadKey(id))
	return ready, nil
}

func (s *Service) process(ctx context.Context, data []byte) ([]byte, error) {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out, err := imaging.Square(data, AvatarSize)
	switch {
	case errors.Is(err, imaging.ErrUnsupported):
		return nil, fmt.Errorf("%w: not a supported image (JPEG, PNG, WebP, GIF)", ErrInvalidArgument)
	case errors.Is(err, imaging.ErrTooLarge):
		return nil, fmt.Errorf("%w: image is larger than %d pixels", ErrInvalidArgument, imaging.MaxPixels)
	case err != nil:
		return nil, err
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id int64) (store.Media, error) {
	m, err := store.New(s.pool).GetMedia(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Media{}, ErrNotFound
	}
	if err != nil {
		return store.Media{}, fmt.Errorf("get media: %w", err)
	}
	return m, nil
}

// URL 回傳 READY 媒體的公開網址；其他狀態回傳空字串。
func (s *Service) URL(m store.Media) string {
	if m.State != StateReady {
		return ""
	}
	return s.cfg.PublicBaseURL + "/" + publicKey(m)
}

// PurgeUser 在帳號刪除時清除該使用者的所有媒體（物件與資料列）。先寫入墓碑，之後他的寫入一律被拒；可重複執行。
func (s *Service) PurgeUser(ctx context.Context, ownerID int64) (int, error) {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, ownerID) }); err != nil {
		return 0, err
	}
	total := 0
	for {
		rows, err := store.New(s.pool).ListMediaOfOwner(ctx, store.ListMediaOfOwnerParams{OwnerID: ownerID, MaxRows: purgeBatchSize})
		if err != nil {
			return total, fmt.Errorf("list media: %w", err)
		}
		if len(rows) == 0 {
			return total, nil
		}
		ids := make([]int64, len(rows))
		var keys []string
		for i, r := range rows {
			ids[i] = r.ID
			// PENDING 的也可能已寫出公開檔（處理到一半），兩個都刪。
			keys = append(keys, uploadKey(r.ID), publicKey(store.Media{ID: r.ID, Purpose: PurposeAvatar}))
		}
		if err := s.store.Remove(ctx, keys...); err != nil {
			return total, err
		}
		if err := store.New(s.pool).DeleteMedia(ctx, ids); err != nil {
			return total, fmt.Errorf("delete media: %w", err)
		}
		total += len(ids)
	}
}

// SweepExpired 刪除建立超過 maxAge 仍未完成的上傳，回傳刪除筆數。
func (s *Service) SweepExpired(ctx context.Context, maxAge time.Duration) (int, error) {
	ids, err := store.New(s.pool).ListExpiredPending(ctx, store.ListExpiredPendingParams{
		Before: s.now().Add(-maxAge), MaxRows: purgeBatchSize,
	})
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	deleted, err := store.New(s.pool).DeletePendingMedia(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("delete media: %w", err)
	}
	keys := make([]string, len(deleted))
	for i, id := range deleted {
		keys[i] = uploadKey(id)
	}
	// 原檔也會由 bucket 的 lifecycle 刪除，這裡失敗不影響結果。
	s.removeBestEffort(ctx, keys...)
	return len(deleted), nil
}

func (s *Service) removeBestEffort(ctx context.Context, keys ...string) {
	if err := s.store.Remove(context.WithoutCancel(ctx), keys...); err != nil {
		slog.WarnContext(ctx, "remove object failed", "keys", keys, "err", err)
	}
}

func timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC().Truncate(time.Microsecond), Valid: true}
}

func uploadKey(id int64) string { return UploadPrefix + strconv.FormatInt(id, 10) }

func publicKey(m store.Media) string {
	return AvatarPrefix + strconv.FormatInt(m.ID, 10) + ".jpg"
}
