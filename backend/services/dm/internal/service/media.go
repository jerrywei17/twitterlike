package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	mediav1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1"
	"github.com/jerrywei17/twitterlike/backend/services/dm/internal/store"
)

const (
	// MaxMedia 是一則訊息最多附加的圖片數。
	MaxMedia = 4
	// MaxAltTextLength 是替代文字的長度上限（code point）。
	MaxAltTextLength = 1000
	// MaxMediaAge：只接受這段時間內上傳的圖片。media 服務會清除 24 小時內沒有用上的圖片，
	// 使用是由事件非同步記錄的，所以這裡留下足夠的餘裕（同 tweet）。
	MaxMediaAge = 6 * time.Hour
	// maxMediaReq 是 media BatchGetMedia 一次最多的 ID 數。
	maxMediaReq = 100
)

// ErrMediaNotUsable：媒體不存在、不是傳送者的、不是處理完成的私訊圖片、已用在別的訊息，或上傳太久。
var ErrMediaNotUsable = errors.New("media cannot be attached")

// MediaClient 是 dm 用到的 MediaService 方法。
type MediaClient interface {
	BatchGetMedia(context.Context, *mediav1.BatchGetMediaRequest) (*mediav1.BatchGetMediaResponse, error)
}

// MediaInput 是傳送時要附加的圖片。
type MediaInput struct {
	MediaID int64
	AltText string
}

// MessageMedia 是訊息附加的圖片；URL 是讀取時向 media 服務取得的簽章網址（無法取得時為空字串）。
type MessageMedia struct {
	MediaID       int64
	URL           string
	Width, Height int32
	AltText       string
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
		if n := utf8.RuneCountInString(m.AltText); n > MaxAltTextLength {
			return fmt.Errorf("%w: alt_text has %d characters, max %d", ErrInvalidArgument, n, MaxAltTextLength)
		}
	}
	return nil
}

// resolveMedia 向 media 服務確認每個媒體都是傳送者本人、處理完成、近期上傳的私訊圖片，依輸入順序回傳。
// 是否已用在別的訊息由 message_media.media_id 的唯一限制確認。
func (s *Service) resolveMedia(ctx context.Context, sender int64, in []MediaInput) ([]MessageMedia, error) {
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
	out := make([]MessageMedia, len(in))
	for i, want := range in {
		m, ok := byID[want.MediaID]
		switch {
		case !ok || m.GetOwnerId() != sender:
			return nil, fmt.Errorf("%w: %d not found", ErrMediaNotUsable, want.MediaID)
		case m.GetPurpose() != mediav1.MediaPurpose_MEDIA_PURPOSE_DM_IMAGE || m.GetState() != mediav1.MediaState_MEDIA_STATE_READY:
			return nil, fmt.Errorf("%w: %d is not a processed direct message image", ErrMediaNotUsable, want.MediaID)
		case s.now().Sub(m.GetCreateTime().AsTime()) > MaxMediaAge:
			return nil, fmt.Errorf("%w: %d was uploaded too long ago", ErrMediaNotUsable, want.MediaID)
		}
		out[i] = MessageMedia{MediaID: want.MediaID, URL: m.GetUrl(), Width: m.GetWidth(), Height: m.GetHeight(), AltText: want.AltText}
	}
	return out, nil
}

// attachMedia 為一對一訊息 msgs 填上附加的圖片與網址。media 服務無法使用時網址留空（訊息仍照常回傳）。
func (s *Service) attachMedia(ctx context.Context, q *store.Queries, msgs []*Message) error {
	return s.attachMediaRows(ctx, msgs, func(ids []int64) ([]store.ListMediaOfMessagesRow, error) {
		return q.ListMediaOfMessages(ctx, ids)
	})
}

// attachGroupMedia 同 attachMedia，用於群組訊息。
func (s *Service) attachGroupMedia(ctx context.Context, q *store.Queries, msgs []*Message) error {
	return s.attachMediaRows(ctx, msgs, func(ids []int64) ([]store.ListMediaOfMessagesRow, error) {
		rows, err := q.ListMediaOfGroupMessages(ctx, ids)
		out := make([]store.ListMediaOfMessagesRow, len(rows))
		for i, r := range rows {
			out[i] = store.ListMediaOfMessagesRow(r)
		}
		return out, err
	})
}

func (s *Service) attachMediaRows(ctx context.Context, msgs []*Message, list func([]int64) ([]store.ListMediaOfMessagesRow, error)) error {
	if len(msgs) == 0 {
		return nil
	}
	ids := make([]int64, len(msgs))
	byID := make(map[int64]*Message, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
		byID[m.ID] = m
	}
	rows, err := list(ids)
	if err != nil {
		return fmt.Errorf("list media: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	mediaIDs := make([]int64, len(rows))
	for i, r := range rows {
		mediaIDs[i] = r.MediaID
	}
	urls := s.mediaURLs(ctx, mediaIDs)
	for _, r := range rows {
		m := byID[r.MessageID]
		m.Media = append(m.Media, MessageMedia{MediaID: r.MediaID, URL: urls[r.MediaID], Width: r.Width, Height: r.Height, AltText: r.AltText})
	}
	return nil
}

// mediaURLs 向 media 服務取得網址（每次最多 maxMediaReq 個）；失敗時回傳已取得的部分。
func (s *Service) mediaURLs(ctx context.Context, ids []int64) map[int64]string {
	out := make(map[int64]string, len(ids))
	if s.media == nil {
		return out
	}
	for start := 0; start < len(ids); start += maxMediaReq {
		chunk := ids[start:min(start+maxMediaReq, len(ids))]
		res, err := s.media.BatchGetMedia(ctx, &mediav1.BatchGetMediaRequest{MediaIds: chunk})
		if err != nil {
			slog.WarnContext(ctx, "media unavailable; images without url", "err", err)
			return out
		}
		for _, m := range res.GetMedia() {
			out[m.GetMediaId()] = m.GetUrl()
		}
	}
	return out
}
