package service

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	// MaxMedia 是一則貼文最多附加的圖片數；影片與 GIF 一則只能一個，且不能和其他媒體一起。
	MaxMedia = 4

	// 對應 tweet.v1.MediaType，存在 tweet_media.kind。
	KindImage int16 = 1
	KindVideo int16 = 2
	KindGIF   int16 = 3
	// MaxAltTextLen 是替代文字的長度上限（code point）。
	MaxAltTextLen = 1000
	// MaxMediaAge：只接受這段時間內上傳的圖片。media 服務會清除 24 小時內沒有用在貼文上的圖片，
	// 附加是由事件非同步記錄的，所以這裡留下足夠的餘裕。
	MaxMediaAge = 6 * time.Hour
)

var (
	// ErrMediaNotFound：媒體不存在或不是自己的。
	ErrMediaNotFound = errors.New("media not found")
	// ErrMediaNotUsable：不是已完成的貼文媒體、已用在別的貼文，或上傳太久。
	ErrMediaNotUsable = errors.New("media cannot be attached")
)

// MediaClient 是 tweet 服務用到的 MediaService 方法。
type MediaClient interface {
	BatchGetMedia(context.Context, *mediav1.BatchGetMediaRequest) (*mediav1.BatchGetMediaResponse, error)
}

// WithMedia 啟用附加圖片；未設定時發文附加圖片一律失敗。
func (s *Service) WithMedia(m MediaClient) *Service {
	s.media = m
	return s
}

// MediaInput 是發文時要附加的圖片。
type MediaInput struct {
	MediaID int64
	AltText string
}

func validateMediaInputs(in []MediaInput) error {
	if len(in) > MaxMedia {
		return fmt.Errorf("%w: at most %d images", ErrInvalidArgument, MaxMedia)
	}
	seen := map[int64]bool{}
	for _, m := range in {
		if m.MediaID <= 0 {
			return fmt.Errorf("%w: invalid media_id", ErrInvalidArgument)
		}
		if seen[m.MediaID] {
			return fmt.Errorf("%w: duplicate media_id %d", ErrInvalidArgument, m.MediaID)
		}
		seen[m.MediaID] = true
		if !utf8.ValidString(m.AltText) {
			return fmt.Errorf("%w: alt_text is not valid UTF-8", ErrInvalidArgument)
		}
		if n := utf8.RuneCountInString(m.AltText); n > MaxAltTextLen {
			return fmt.Errorf("%w: alt_text has %d characters, max %d", ErrInvalidArgument, n, MaxAltTextLen)
		}
	}
	return nil
}

// kinds 是可附加在貼文上的媒體用途。
var kinds = map[mediav1.MediaPurpose]int16{
	mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_IMAGE: KindImage,
	mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_VIDEO: KindVideo,
	mediav1.MediaPurpose_MEDIA_PURPOSE_TWEET_GIF:   KindGIF,
}

// resolveMedia 向 media 服務確認每個媒體都是作者本人、已完成、近期上傳的貼文媒體，依輸入順序回傳要寫入的列。
// 影片與 GIF 一則只能一個，且不能和其他媒體一起。
func (s *Service) resolveMedia(ctx context.Context, authorID int64, in []MediaInput) ([]store.TweetMedia, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if s.media == nil {
		return nil, fmt.Errorf("%w: media service not configured", ErrUpstream)
	}
	ids := make([]int64, len(in))
	for i, m := range in {
		ids[i] = m.MediaID
	}
	res, err := s.media.BatchGetMedia(ctx, &mediav1.BatchGetMediaRequest{MediaIds: ids})
	if err != nil {
		return nil, fmt.Errorf("%w: get media: %w", ErrUpstream, err)
	}
	byID := map[int64]*mediav1.Media{}
	for _, m := range res.GetMedia() {
		byID[m.GetMediaId()] = m
	}
	out := make([]store.TweetMedia, len(in))
	for i, want := range in {
		m, ok := byID[want.MediaID]
		if !ok || m.GetOwnerId() != authorID {
			return nil, fmt.Errorf("%w: %d", ErrMediaNotFound, want.MediaID)
		}
		kind, ok := kinds[m.GetPurpose()]
		if !ok || m.GetState() != mediav1.MediaState_MEDIA_STATE_READY || m.GetUrl() == "" {
			return nil, fmt.Errorf("%w: %d is not processed tweet media", ErrMediaNotUsable, want.MediaID)
		}
		if s.now().Sub(m.GetCreateTime().AsTime()) > MaxMediaAge {
			return nil, fmt.Errorf("%w: %d was uploaded too long ago, upload it again", ErrMediaNotUsable, want.MediaID)
		}
		out[i] = store.TweetMedia{
			MediaID: want.MediaID, Position: int16(i), Url: m.GetUrl(),
			Width: m.GetWidth(), Height: m.GetHeight(), AltText: want.AltText,
			Kind: kind, PosterUrl: m.GetPosterUrl(), DurationMs: m.GetDurationMs(),
		}
	}
	if err := checkMediaKinds(out); err != nil {
		return nil, err
	}
	return out, nil
}

// checkMediaKinds：最多 MaxMedia 個；影片與 GIF 一則只能一個，且不能和其他媒體一起。
func checkMediaKinds(media []store.TweetMedia) error {
	if len(media) > MaxMedia {
		return fmt.Errorf("%w: at most %d images", ErrInvalidArgument, MaxMedia)
	}
	for _, m := range media {
		if m.Kind != KindImage && len(media) > 1 {
			return fmt.Errorf("%w: a video or GIF must be the only media of a tweet", ErrInvalidArgument)
		}
	}
	return nil
}

// insertMedia 在發文（或編輯）的交易中寫入媒體，m.AddedIn 為加入的版本；媒體已用在別的貼文時回傳 ErrMediaNotUsable。
func insertMedia(ctx context.Context, tx pgx.Tx, tweetID int64, media []store.TweetMedia) error {
	q := store.New(tx)
	for _, m := range media {
		err := q.InsertTweetMedia(ctx, store.InsertTweetMediaParams{
			MediaID: m.MediaID, TweetID: tweetID, Position: m.Position,
			Url: m.Url, Width: m.Width, Height: m.Height, AltText: m.AltText,
			Kind: m.Kind, PosterUrl: m.PosterUrl, DurationMs: m.DurationMs, AddedIn: m.AddedIn,
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %d is already attached to another tweet", ErrMediaNotUsable, m.MediaID)
		}
		if err != nil {
			return fmt.Errorf("insert media: %w", err)
		}
	}
	return nil
}

// mediaOf 回傳每則貼文的圖片（依順序）。
func mediaOf(ctx context.Context, q *store.Queries, tweetIDs []int64) (map[int64][]store.TweetMedia, error) {
	out := map[int64][]store.TweetMedia{}
	if len(tweetIDs) == 0 {
		return out, nil
	}
	rows, err := q.MediaOfTweets(ctx, tweetIDs)
	if err != nil {
		return nil, fmt.Errorf("media of tweets: %w", err)
	}
	for _, r := range rows {
		out[r.TweetID] = append(out[r.TweetID], r)
	}
	return out, nil
}
