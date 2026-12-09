// Package service 是 media 服務的業務邏輯：建立上傳、處理上傳完成的檔案、附加到貼文、清除資料。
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

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/imaging"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/storage"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
)

// 對應 media.v1.MediaPurpose 與 MediaState。
const (
	PurposeAvatar     int16 = 1
	PurposeTweetImage int16 = 2
	PurposeTweetVideo int16 = 3
	PurposeTweetGIF   int16 = 4
	PurposeBanner     int16 = 5
	PurposeDMImage    int16 = 6

	StatePending    int16 = 1
	StateReady      int16 = 2
	StateProcessing int16 = 3
	StateFailed     int16 = 4
)

const (
	AvatarSize = 400
	// 個人頁封面圖（3:1）。
	BannerWidth, BannerHeight = 1500, 500
	// 貼文圖片的長邊上限。
	TweetImageMaxSide = 2048

	MaxBatchSize = 100

	// 物件 key 的前綴：uploads/ 是客戶端上傳的原檔（私有，1 天後由 lifecycle 刪除），
	// avatars/、banners/、images/、videos/ 是處理後的公開檔（頭像、個人頁封面、貼文圖片、影片與 GIF 的 MP4 和封面），
	// dm/ 是處理後的私訊圖片（私有，以簽章網址讀取）。
	UploadPrefix  = "uploads/"
	AvatarPrefix  = "avatars/"
	BannerPrefix  = "banners/"
	ImagePrefix   = "images/"
	VideoPrefix   = "videos/"
	DMImagePrefix = "dm/"

	// 私訊圖片的簽章網址：簽章時間對齊到 DMURLWindow（同一時段內網址相同，瀏覽器可以快取），有效 DMURLExpiry，
	// 所以取得的網址至少還有 DMURLExpiry - DMURLWindow 可用。
	DMURLWindow = 30 * time.Minute
	DMURLExpiry = 2 * time.Hour

	purgeBatchSize = 500
	// 同時處理的圖片數；每張最多解碼 imaging.MaxPixels 像素，用來限制記憶體用量。
	maxConcurrentProcessing = 2
)

// PublicPrefixes 是可公開讀取的物件前綴。
var PublicPrefixes = []string{AvatarPrefix, BannerPrefix, ImagePrefix, VideoPrefix}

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
	MaxVideoBytes  int64         `env:"MEDIA_MAX_VIDEO_BYTES" envDefault:"104857600"`
	MaxGIFBytes    int64         `env:"MEDIA_MAX_GIF_BYTES" envDefault:"15728640"`
	UploadTTL      time.Duration `env:"MEDIA_UPLOAD_TTL" envDefault:"15m"`
}

type Service struct {
	pool  *pgxpool.Pool
	ids   *idgen.Generator
	store *storage.Storage
	cfg   Config
	sem   chan struct{}
	now   func() time.Time
	video videoWorker
	// profiles 確認頭像、封面是否仍在使用（見 SweepUnusedProfileMedia）。
	profiles ProfileClient
}

func New(pool *pgxpool.Pool, ids *idgen.Generator, st *storage.Storage, cfg Config) *Service {
	cfg.PublicBaseURL = strings.TrimRight(cfg.PublicBaseURL, "/")
	s := &Service{
		pool: pool, ids: ids, store: st, cfg: cfg,
		sem: make(chan struct{}, maxConcurrentProcessing),
		now: time.Now,
	}
	s.video.init()
	return s
}

// maxBytes 是各用途的上傳大小上限。
func (s *Service) maxBytes(purpose int16) int64 {
	switch purpose {
	case PurposeTweetVideo:
		return s.cfg.MaxVideoBytes
	case PurposeTweetGIF:
		return s.cfg.MaxGIFBytes
	default:
		return s.cfg.MaxUploadBytes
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
	switch purpose {
	case PurposeAvatar, PurposeBanner, PurposeTweetImage, PurposeDMImage:
	case PurposeTweetVideo, PurposeTweetGIF:
		if !s.video.enabled {
			return Upload{}, fmt.Errorf("%w: video is not supported on this server", ErrInvalidArgument)
		}
	default:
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
	limit := s.maxBytes(purpose)
	up, err := s.store.PresignPost(ctx, uploadKey(id), limit, expires)
	if err != nil {
		return Upload{}, err
	}
	return Upload{Media: m, URL: up.URL, Fields: up.Fields, MaxBytes: limit, Expires: expires}, nil
}

// CompleteUpload 處理已上傳的原檔並把媒體標成 READY。已經 READY 時直接回傳（冪等）。
// 影片與 GIF 改為在背景轉檔，回傳 PROCESSING（見 completeVideo）。
func (s *Service) CompleteUpload(ctx context.Context, ownerID, id int64) (store.Media, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return store.Media{}, err
	}
	if m.OwnerID != ownerID {
		return store.Media{}, ErrNotFound
	}
	if isVideo(m.Purpose) {
		return s.completeVideo(ctx, m)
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

	out, err := s.process(ctx, m.Purpose, data)
	if err != nil {
		return store.Media{}, err
	}
	key := objectKey(m.ID, m.Purpose)
	cacheControl := "public, max-age=31536000, immutable"
	if m.Purpose == PurposeDMImage {
		cacheControl = "private, max-age=7200" // 不讓共用快取（CDN、proxy）保存；簽章網址最多有效 DMURLExpiry
	}
	if err := s.store.Put(ctx, key, out.Data, "image/jpeg", cacheControl); err != nil {
		return store.Media{}, err
	}

	var ready store.Media
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, ownerID); err != nil {
			return err
		}
		ready, err = store.New(tx).MarkReady(ctx, store.MarkReadyParams{
			ID: id, Width: int32(out.Width), Height: int32(out.Height),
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

// process 依用途處理圖片：頭像裁成正方形，封面裁成 3:1，貼文圖片保持比例縮小。
func (s *Service) process(ctx context.Context, purpose int16, data []byte) (imaging.Image, error) {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return imaging.Image{}, ctx.Err()
	}
	var out imaging.Image
	var err error
	switch purpose {
	case PurposeAvatar:
		out.Data, err = imaging.Square(data, AvatarSize)
		out.Width, out.Height = AvatarSize, AvatarSize
	case PurposeBanner:
		out.Data, err = imaging.Cover(data, BannerWidth, BannerHeight)
		out.Width, out.Height = BannerWidth, BannerHeight
	default:
		out, err = imaging.Fit(data, TweetImageMaxSide)
	}
	switch {
	case errors.Is(err, imaging.ErrUnsupported):
		return imaging.Image{}, fmt.Errorf("%w: not a supported image (JPEG, PNG, WebP, GIF)", ErrInvalidArgument)
	case errors.Is(err, imaging.ErrTooLarge):
		return imaging.Image{}, fmt.Errorf("%w: image is larger than %d pixels", ErrInvalidArgument, imaging.MaxPixels)
	case err != nil:
		return imaging.Image{}, err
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

// BatchGet 依 ids 順序回傳找得到的媒體；重複的 ID 只回傳一次。
func (s *Service) BatchGet(ctx context.Context, ids []int64) ([]store.Media, error) {
	if len(ids) > MaxBatchSize {
		return nil, fmt.Errorf("%w: at most %d ids", ErrInvalidArgument, MaxBatchSize)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := store.New(s.pool).BatchGetMedia(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("batch get media: %w", err)
	}
	byID := make(map[int64]store.Media, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := make([]store.Media, 0, len(rows))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
			delete(byID, id)
		}
	}
	return out, nil
}

// URL 回傳 READY 媒體的網址：私訊圖片是簽章網址（見 DMURLWindow），其他是公開網址；其他狀態回傳空字串。
func (s *Service) URL(m store.Media) string {
	if m.State != StateReady {
		return ""
	}
	if m.Purpose == PurposeDMImage {
		u, err := s.store.PresignGet(objectKey(m.ID, m.Purpose), s.now().Truncate(DMURLWindow), DMURLExpiry)
		if err != nil {
			slog.Error("presign dm image", "media_id", m.ID, "err", err)
			return ""
		}
		return u
	}
	return s.cfg.PublicBaseURL + "/" + objectKey(m.ID, m.Purpose)
}

// PosterURL 回傳 READY 的影片與 GIF 的封面網址；其他情況回傳空字串。
func (s *Service) PosterURL(m store.Media) string {
	if m.State != StateReady || !isVideo(m.Purpose) {
		return ""
	}
	return s.cfg.PublicBaseURL + "/" + posterKey(m.ID)
}

// AttachToTweet 記錄貼文圖片已用在 tweetID（TweetCreated 事件），之後不會被當成未使用而清除。可重複執行。
func (s *Service) AttachToTweet(ctx context.Context, ownerID, tweetID int64, mediaIDs []int64) error {
	if len(mediaIDs) == 0 {
		return nil
	}
	n, err := store.New(s.pool).AttachToTweet(ctx, store.AttachToTweetParams{
		TweetID: pgtype.Int8{Int64: tweetID, Valid: true}, Ids: mediaIDs, OwnerID: ownerID,
	})
	if err != nil {
		return fmt.Errorf("attach media: %w", err)
	}
	if n < int64(len(mediaIDs)) {
		// 重複處理同一事件，或圖片已被清除（tweet 服務只接受 6 小時內的上傳，正常不會發生）。
		slog.InfoContext(ctx, "some media not attached", "tweet_id", tweetID, "media", len(mediaIDs), "attached", n)
	}
	return nil
}

// AttachToDirectMessage 記錄私訊圖片已用在 messageID（DirectMessageSent 事件），之後不會被當成未使用而清除。可重複執行。
// 群組訊息（groupID 非 0）記錄群組；群組已刪除時（事件晚於 DirectMessageGroupDeleted 處理）直接刪除圖片。
func (s *Service) AttachToDirectMessage(ctx context.Context, senderID, recipientID, groupID, messageID int64, mediaIDs []int64) error {
	if len(mediaIDs) == 0 {
		return nil
	}
	p := store.AttachToDirectMessageParams{MessageID: pgtype.Int8{Int64: messageID, Valid: true}, Ids: mediaIDs, OwnerID: senderID}
	if groupID != 0 {
		p.GroupID = pgtype.Int8{Int64: groupID, Valid: true}
	} else {
		p.PeerID = pgtype.Int8{Int64: recipientID, Valid: true}
	}
	q := store.New(s.pool)
	n, err := q.AttachToDirectMessage(ctx, p)
	if err != nil {
		return fmt.Errorf("attach media: %w", err)
	}
	if n < int64(len(mediaIDs)) {
		slog.InfoContext(ctx, "some media not attached", "message_id", messageID, "media", len(mediaIDs), "attached", n)
	}
	if groupID == 0 {
		return nil
	}
	deleted, err := q.IsDirectMessageGroupDeleted(ctx, groupID)
	if err != nil {
		return fmt.Errorf("check group: %w", err)
	}
	if deleted {
		_, err = s.DeleteDirectMessageGroupMedia(ctx, groupID)
	}
	return err
}

// DeleteDirectMessageGroupMedia 刪除群組中所有訊息的圖片（DirectMessageGroupDeleted 事件），並記錄群組已刪除。可重複執行。
func (s *Service) DeleteDirectMessageGroupMedia(ctx context.Context, groupID int64) (int, error) {
	q := store.New(s.pool)
	if err := q.InsertDeletedDirectMessageGroup(ctx, groupID); err != nil {
		return 0, fmt.Errorf("record deleted group: %w", err)
	}
	return s.purgeBatches(ctx, func() ([]mediaRef, error) {
		rows, err := q.ListMediaOfDirectMessageGroup(ctx, store.ListMediaOfDirectMessageGroupParams{
			GroupID: pgtype.Int8{Int64: groupID, Valid: true}, MaxRows: purgeBatchSize,
		})
		out := make([]mediaRef, len(rows))
		for i, r := range rows {
			out[i] = mediaRef{r.ID, r.Purpose}
		}
		return out, err
	})
}

// DeleteDirectMessageMedia 刪除被收回的私訊的圖片（DirectMessageUnsent 事件）：先刪物件再刪資料列，失敗時可重試。
func (s *Service) DeleteDirectMessageMedia(ctx context.Context, senderID, messageID int64) (int, error) {
	rows, err := store.New(s.pool).ListMediaOfDirectMessage(ctx, store.ListMediaOfDirectMessageParams{
		MessageID: pgtype.Int8{Int64: messageID, Valid: true}, OwnerID: senderID,
	})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	refs := make([]mediaRef, len(rows))
	for i, r := range rows {
		refs[i] = mediaRef{r.ID, r.Purpose}
	}
	if err := s.deleteRefs(ctx, refs); err != nil {
		return 0, err
	}
	return len(refs), nil
}

// DeleteTweetMedia 刪除貼文的圖片（TweetDeleted 事件）：先刪物件再刪資料列，失敗時可重試。
func (s *Service) DeleteTweetMedia(ctx context.Context, ownerID, tweetID int64) (int, error) {
	rows, err := store.New(s.pool).ListMediaOfTweet(ctx, store.ListMediaOfTweetParams{
		TweetID: pgtype.Int8{Int64: tweetID, Valid: true}, OwnerID: ownerID,
	})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	ids := make([]int64, len(rows))
	var keys []string
	for i, r := range rows {
		ids[i] = r.ID
		keys = append(keys, objectKeys(r.ID, r.Purpose)...)
	}
	if err := s.store.Remove(ctx, keys...); err != nil {
		return 0, err
	}
	if err := store.New(s.pool).DeleteMedia(ctx, ids); err != nil {
		return 0, fmt.Errorf("delete media: %w", err)
	}
	return len(ids), nil
}

// DeleteProfileMedia 刪除個人檔案不再使用的頭像或封面（ProfileMediaReleased 事件）：先刪物件再刪資料列，失敗時可重試。
// 不是 ownerID 的、不是頭像或封面的、已刪除的媒體不動作。
func (s *Service) DeleteProfileMedia(ctx context.Context, ownerID, mediaID int64) (bool, error) {
	m, err := store.New(s.pool).GetProfileMedia(ctx, store.GetProfileMediaParams{ID: mediaID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get media: %w", err)
	}
	if err := s.store.Remove(ctx, objectKeys(m.ID, m.Purpose)...); err != nil {
		return false, err
	}
	if err := store.New(s.pool).DeleteMedia(ctx, []int64{m.ID}); err != nil {
		return false, fmt.Errorf("delete media: %w", err)
	}
	return true, nil
}

// PurgeUser 在帳號刪除時清除該使用者的所有媒體（物件與資料列），以及別人在私訊中傳給他的圖片（對話已整個刪除）。
// 先寫入墓碑，之後他的寫入一律被拒；可重複執行。
func (s *Service) PurgeUser(ctx context.Context, ownerID int64) (int, error) {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tombstone.Bury(ctx, tx, ownerID) }); err != nil {
		return 0, err
	}
	q := store.New(s.pool)
	own, err := s.purgeBatches(ctx, func() ([]mediaRef, error) {
		rows, err := q.ListMediaOfOwner(ctx, store.ListMediaOfOwnerParams{OwnerID: ownerID, MaxRows: purgeBatchSize})
		out := make([]mediaRef, len(rows))
		for i, r := range rows {
			out[i] = mediaRef{r.ID, r.Purpose}
		}
		return out, err
	})
	if err != nil {
		return own, err
	}
	received, err := s.purgeBatches(ctx, func() ([]mediaRef, error) {
		rows, err := q.ListDirectMessageMediaFrom(ctx, store.ListDirectMessageMediaFromParams{
			PeerID: pgtype.Int8{Int64: ownerID, Valid: true}, MaxRows: purgeBatchSize,
		})
		out := make([]mediaRef, len(rows))
		for i, r := range rows {
			out[i] = mediaRef{r.ID, r.Purpose}
		}
		return out, err
	})
	return own + received, err
}

type mediaRef struct {
	id      int64
	purpose int16
}

// purgeBatches 重複取出一批媒體（next）並刪除物件與資料列，直到沒有為止。
func (s *Service) purgeBatches(ctx context.Context, next func() ([]mediaRef, error)) (int, error) {
	total := 0
	for {
		rows, err := next()
		if err != nil {
			return total, fmt.Errorf("list media: %w", err)
		}
		if len(rows) == 0 {
			return total, nil
		}
		if err := s.deleteRefs(ctx, rows); err != nil {
			return total, err
		}
		total += len(rows)
	}
}

// deleteRefs 先刪物件（原檔與處理後的檔案）再刪資料列，失敗時可重試。
func (s *Service) deleteRefs(ctx context.Context, refs []mediaRef) error {
	ids := make([]int64, len(refs))
	var keys []string
	for i, r := range refs {
		ids[i] = r.id
		// PENDING 的也可能已寫出處理後的檔案（處理到一半），兩個都刪。
		keys = append(keys, uploadKey(r.id))
		keys = append(keys, objectKeys(r.id, r.purpose)...)
	}
	if err := s.store.Remove(ctx, keys...); err != nil {
		return err
	}
	if err := store.New(s.pool).DeleteMedia(ctx, ids); err != nil {
		return fmt.Errorf("delete media: %w", err)
	}
	return nil
}

// SweepExpired 刪除建立超過 maxAge 仍未完成的上傳、以及沒有用在貼文上的貼文圖片，回傳刪除筆數。
func (s *Service) SweepExpired(ctx context.Context, maxAge time.Duration) (int, error) {
	ids, err := store.New(s.pool).ListExpired(ctx, store.ListExpiredParams{
		Before: s.now().Add(-maxAge), MaxRows: purgeBatchSize,
	})
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	deleted, err := store.New(s.pool).DeleteExpired(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("delete media: %w", err)
	}
	keys := make([]string, 0, 2*len(deleted))
	for _, d := range deleted {
		keys = append(keys, uploadKey(d.ID))
		keys = append(keys, objectKeys(d.ID, d.Purpose)...)
	}
	// 原檔也會由 bucket 的 lifecycle 刪除；公開檔刪除失敗只會留下沒有被引用的檔案。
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

// objectKey 是處理後的主要檔案：頭像、貼文與私訊圖片為 JPEG，影片與 GIF 為 MP4。
func objectKey(id int64, purpose int16) string {
	switch purpose {
	case PurposeDMImage:
		return DMImagePrefix + strconv.FormatInt(id, 10) + ".jpg"
	case PurposeAvatar:
		return AvatarPrefix + strconv.FormatInt(id, 10) + ".jpg"
	case PurposeBanner:
		return BannerPrefix + strconv.FormatInt(id, 10) + ".jpg"
	case PurposeTweetVideo, PurposeTweetGIF:
		return VideoPrefix + strconv.FormatInt(id, 10) + ".mp4"
	default:
		return ImagePrefix + strconv.FormatInt(id, 10) + ".jpg"
	}
}

// posterKey 是影片與 GIF 的封面。
func posterKey(id int64) string { return VideoPrefix + strconv.FormatInt(id, 10) + ".jpg" }

// objectKeys 是媒體所有處理後的檔案（刪除時用）。
func objectKeys(id int64, purpose int16) []string {
	if isVideo(purpose) {
		return []string{objectKey(id, purpose), posterKey(id)}
	}
	return []string{objectKey(id, purpose)}
}

func isVideo(purpose int16) bool { return purpose == PurposeTweetVideo || purpose == PurposeTweetGIF }
