package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/storage"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/video"
)

const (
	// VideoMaxSide 是輸出影片與 GIF 的長邊上限。
	VideoMaxSide = 1280
	// VideoMaxDuration、GIFMaxDuration 是輸入長度上限。
	VideoMaxDuration = 140 * time.Second
	GIFMaxDuration   = 60 * time.Second

	// videoTimeout 是單一轉檔的時間上限；videoStaleAfter 之後仍在 PROCESSING 視為中斷（例如服務重啟），
	// 再次呼叫 CompleteUpload 時重新開始。
	videoTimeout    = 10 * time.Minute
	videoStaleAfter = videoTimeout + 5*time.Minute
	// 同時進行的轉檔數（ffmpeg 很吃 CPU）。
	maxConcurrentVideo = 1
)

// 轉檔失敗的原因代碼：存在 failure 欄位，也放在 CompleteUpload 的 INVALID_ARGUMENT 訊息中。
const (
	FailureUnsupported = "UNSUPPORTED"
	FailureTooLong     = "TOO_LONG"
	FailureTooLarge    = "TOO_LARGE"
	FailureProcessing  = "PROCESSING_FAILED"
)

// videoWorker 在背景執行轉檔。Close 會取消進行中的轉檔並等待結束（中斷的轉檔之後會被重新開始）。
type videoWorker struct {
	enabled bool
	sem     chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func (w *videoWorker) init() {
	w.enabled = video.Available()
	w.sem = make(chan struct{}, maxConcurrentVideo)
	w.ctx, w.cancel = context.WithCancel(context.Background())
}

// Close 停止背景轉檔並等待結束。
func (s *Service) Close() {
	s.video.cancel()
	s.video.wg.Wait()
}

// WaitVideo 等待目前所有背景轉檔結束（測試用）。
func (s *Service) WaitVideo() { s.video.wg.Wait() }

// VideoEnabled 回報這台機器能否處理影片（有 ffmpeg）。
func (s *Service) VideoEnabled() bool { return s.video.enabled }

// completeVideo 開始（或回報）影片與 GIF 的背景轉檔。
func (s *Service) completeVideo(ctx context.Context, m store.Media) (store.Media, error) {
	switch m.State {
	case StateReady:
		return m, nil
	case StateFailed:
		return store.Media{}, fmt.Errorf("%w: %s", ErrInvalidArgument, m.Failure)
	case StateProcessing:
		if m.ProcessingAt.Valid && s.now().Sub(m.ProcessingAt.Time) < videoStaleAfter {
			return m, nil
		}
	}
	if !s.video.enabled {
		return store.Media{}, fmt.Errorf("%w: video is not supported on this server", ErrInvalidArgument)
	}
	size, err := s.store.Size(ctx, uploadKey(m.ID))
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return store.Media{}, ErrNotUploaded
	case err != nil:
		return store.Media{}, fmt.Errorf("stat upload: %w", err)
	case size > s.maxBytes(m.Purpose):
		return store.Media{}, fmt.Errorf("%w: %s: file is larger than %d bytes", ErrInvalidArgument, FailureTooLarge, s.maxBytes(m.Purpose))
	}

	now := s.now()
	var started store.Media
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, m.OwnerID); err != nil {
			return err
		}
		started, err = store.New(tx).MarkProcessing(ctx, store.MarkProcessingParams{
			ID: m.ID, Now: timestamptz(now), StaleBefore: timestamptz(now.Add(-videoStaleAfter)),
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// 並行的呼叫已經開始轉檔，或已完成、失敗
		cur, gerr := s.Get(ctx, m.ID)
		if gerr != nil {
			return store.Media{}, gerr
		}
		if cur.State == StateFailed {
			return store.Media{}, fmt.Errorf("%w: %s", ErrInvalidArgument, cur.Failure)
		}
		return cur, nil
	}
	if err != nil {
		return store.Media{}, err
	}
	s.video.wg.Add(1)
	go func() {
		defer s.video.wg.Done()
		s.processVideo(started)
	}()
	return started, nil
}

// processVideo 下載原檔、檢查、轉檔、產生封面並上傳，最後標成 READY 或 FAILED。
func (s *Service) processVideo(m store.Media) {
	ctx, cancel := context.WithTimeout(s.video.ctx, videoTimeout)
	defer cancel()
	log := slog.With("media_id", m.ID, "purpose", m.Purpose)

	select {
	case s.video.sem <- struct{}{}:
		defer func() { <-s.video.sem }()
	case <-ctx.Done():
		return // 服務關閉：保持 PROCESSING，逾時後由下一次 CompleteUpload 重新開始
	}

	start := time.Now()
	out, failure, err := s.transcode(ctx, m)
	if errors.Is(err, context.Canceled) && s.video.ctx.Err() != nil {
		return // 服務關閉
	}
	if err != nil {
		log.Warn("video processing failed", "failure", failure, "err", err)
		if _, ferr := store.New(s.pool).MarkFailed(context.WithoutCancel(ctx), store.MarkFailedParams{
			ID: m.ID, ProcessingAt: m.ProcessingAt, Failure: failure,
		}); ferr != nil {
			log.Error("mark failed", "err", ferr)
		}
		s.removeBestEffort(ctx, uploadKey(m.ID))
		return
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, m.OwnerID); err != nil {
			return err
		}
		_, err := store.New(tx).MarkVideoReady(ctx, store.MarkVideoReadyParams{
			ID: m.ID, ProcessingAt: m.ProcessingAt, Width: int32(out.Width), Height: int32(out.Height),
			DurationMs: int32(out.Duration.Milliseconds()), ReadyAt: timestamptz(s.now()),
		})
		return err
	})
	if err != nil {
		log.Info("video result discarded", "err", err)
		// 逾時後被另一次轉檔接手：公開檔是同一組 key，由它負責，不刪。
		// 其他情況（帳號已刪除、媒體已被清除）收拾自己寫出的檔案。
		if !errors.Is(err, pgx.ErrNoRows) || !s.takenOver(ctx, m) {
			s.removeBestEffort(ctx, objectKeys(m.ID, m.Purpose)...)
		}
		return
	}
	s.removeBestEffort(ctx, uploadKey(m.ID))
	log.Info("video ready", "elapsed", time.Since(start).Round(time.Millisecond), "width", out.Width, "height", out.Height)
}

// takenOver 回報媒體是否已由另一次轉檔（processing_at 不同）接手。
func (s *Service) takenOver(ctx context.Context, m store.Media) bool {
	cur, err := s.Get(ctx, m.ID)
	return err == nil && !cur.ProcessingAt.Time.Equal(m.ProcessingAt.Time)
}

// transcode 在暫存目錄中完成轉檔與封面並上傳到公開位置；失敗時回傳原因代碼。
func (s *Service) transcode(ctx context.Context, m store.Media) (video.Info, string, error) {
	dir, err := os.MkdirTemp("", "media-video-*")
	if err != nil {
		return video.Info{}, FailureProcessing, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, out, poster := filepath.Join(dir, "in"), filepath.Join(dir, "out.mp4"), filepath.Join(dir, "poster.jpg")

	if err := s.store.Download(ctx, uploadKey(m.ID), in); err != nil {
		return video.Info{}, FailureProcessing, fmt.Errorf("download: %w", err)
	}
	opt := video.Options{Kind: video.Video, MaxSide: VideoMaxSide, MaxDuration: VideoMaxDuration}
	if m.Purpose == PurposeTweetGIF {
		opt = video.Options{Kind: video.GIF, MaxSide: VideoMaxSide, MaxDuration: GIFMaxDuration}
	}
	info, err := video.Probe(ctx, in, opt.Kind)
	if err == nil {
		err = video.Check(info, opt)
	}
	switch {
	case errors.Is(err, video.ErrTooLong):
		return video.Info{}, FailureTooLong, err
	case errors.Is(err, video.ErrTooLarge):
		return video.Info{}, FailureTooLarge, err
	case err != nil:
		return video.Info{}, FailureUnsupported, err
	}
	if err := video.Transcode(ctx, in, out, info, opt); err != nil {
		return video.Info{}, FailureProcessing, err
	}
	if err := video.Poster(ctx, out, poster); err != nil {
		return video.Info{}, FailureProcessing, err
	}
	result, err := video.Probe(ctx, out, video.Video)
	if err != nil {
		return video.Info{}, FailureProcessing, fmt.Errorf("probe output: %w", err)
	}
	const cache = "public, max-age=31536000, immutable"
	if err := s.store.PutFile(ctx, objectKey(m.ID, m.Purpose), out, "video/mp4", cache); err != nil {
		return video.Info{}, FailureProcessing, err
	}
	if err := s.store.PutFile(ctx, posterKey(m.ID), poster, "image/jpeg", cache); err != nil {
		return video.Info{}, FailureProcessing, err
	}
	return result, "", nil
}
