// Package service 是 tweet 服務的業務邏輯，與傳輸層（Connect）無關。
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	MaxTextLen   = 280
	MaxBatchSize = 100

	MaxRecentUsers   = 100
	MaxRecentPerUser = 200

	DefaultPageSize = 20
	MaxPageSize     = 100

	// TopicTweetEvents 是 tweet 事件的 Kafka topic。
	TopicTweetEvents = "tweet.events.v1"
)

var (
	ErrNotFound         = errors.New("tweet not found")
	ErrInvalidArgument  = errors.New("invalid argument")
	ErrPermissionDenied = errors.New("not the author of this tweet")
	// ErrBlocked：與對方之間有封鎖關係，不能互動或查看。
	ErrBlocked = errors.New("blocked")
	// ErrUpstream：相依的服務暫時無法使用（解析 @提及時）。
	ErrUpstream = errors.New("upstream unavailable")
	// ErrUserDeleted：帳號已刪除（尚未過期的 access token 仍可能呼叫到這裡）。
	ErrUserDeleted = tombstone.ErrUserDeleted
)

// IDGenerator 產生全域唯一、依時間遞增的 ID（libs/idgen.Generator）。
type IDGenerator interface {
	Next() (int64, error)
}

type Service struct {
	pool  *pgxpool.Pool
	ids   IDGenerator
	now   func() time.Time
	users Users
	media MediaClient
	graph Graph
	trend *trendCache
	// 讀取時解析 @提及用的 handle 快取
	handles *handleCache
}

func New(pool *pgxpool.Pool, ids IDGenerator) *Service {
	return &Service{pool: pool, ids: ids, now: time.Now, trend: &trendCache{}, handles: &handleCache{}}
}

// Create 是不引用貼文時的 Post（inReplyTo 非 0 時為回覆）。
func (s *Service) Create(ctx context.Context, authorID int64, text string, inReplyTo int64, mediaIn []MediaInput) (View, error) {
	return s.Post(ctx, authorID, Draft{Text: text, InReplyTo: inReplyTo, Media: mediaIn})
}

// Draft 是要發出的貼文。
type Draft struct {
	Text      string
	InReplyTo int64 // 回覆的對象；0 表示不是回覆
	QuoteOf   int64 // 引用的貼文；0 表示不是引用
	Media     []MediaInput
	Poll      *PollInput // 附加的投票；不能和 Media 一起
}

// Post 建立貼文（可以是回覆、引用），並在同一交易寫入 TweetCreated 事件到 outbox。
// 回覆或引用的對象是轉推時，改為原文。附加圖片時 text 可以是空白（存成空字串）。
func (s *Service) Post(ctx context.Context, authorID int64, d Draft) (View, error) {
	text, inReplyTo, mediaIn := d.Text, d.InReplyTo, d.Media
	if err := validateMediaInputs(mediaIn); err != nil {
		return View{}, err
	}
	var pollLabels []string
	var pollEnds time.Time
	if d.Poll != nil {
		if len(mediaIn) > 0 {
			return View{}, fmt.Errorf("%w: a tweet cannot have both media and a poll", ErrInvalidArgument)
		}
		labels, dur, err := validatePoll(d.Poll)
		if err != nil {
			return View{}, err
		}
		pollLabels, pollEnds = labels, s.now().UTC().Truncate(time.Microsecond).Add(dur)
	}
	if len(mediaIn) > 0 && strings.TrimSpace(text) == "" {
		text = ""
	} else if err := validateText(text); err != nil {
		return View{}, err
	}
	if inReplyTo < 0 {
		return View{}, fmt.Errorf("%w: invalid in_reply_to_tweet_id", ErrInvalidArgument)
	}
	if d.QuoteOf < 0 {
		return View{}, fmt.Errorf("%w: invalid quote_tweet_id", ErrInvalidArgument)
	}
	media, err := s.resolveMedia(ctx, authorID, mediaIn)
	if err != nil {
		return View{}, err
	}
	mentionIDs, mentionRanges, mentioned, err := s.resolveMentions(ctx, text)
	if err != nil {
		return View{}, err
	}
	tweetID, err := s.ids.Next()
	if err != nil {
		return View{}, fmt.Errorf("generate tweet id: %w", err)
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return View{}, fmt.Errorf("generate event id: %w", err)
	}

	t := store.Tweet{
		ID:       tweetID,
		AuthorID: authorID,
		Text:     text,
		// Postgres timestamptz 精度為微秒；先截斷，讓回傳值與之後讀到的一致。
		CreatedAt:      s.now().UTC().Truncate(time.Microsecond),
		ConversationID: tweetID,
		MentionUserIds: mentionIDs,
		MentionRanges:  mentionRanges,
		Hashtags:       hashtagKeys(text),
	}
	if t.MentionUserIds == nil {
		t.MentionUserIds, t.MentionRanges = []int64{}, []int32{}
	}
	var quotedUser int64
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, authorID); err != nil {
			return err
		}
		q := store.New(tx)
		if inReplyTo != 0 {
			parent, err := resolveOriginal(ctx, q, inReplyTo)
			if err != nil {
				return fmt.Errorf("in_reply_to_tweet_id %d: %w", inReplyTo, err)
			}
			if err := s.checkAccess(ctx, q, authorID, parent.AuthorID); err != nil {
				return err
			}
			t.InReplyToTweetID, t.InReplyToUserID, t.ConversationID = parent.ID, parent.AuthorID, parent.ConversationID
			if err := q.AddReplyCount(ctx, store.AddReplyCountParams{ID: parent.ID, Delta: 1}); err != nil {
				return fmt.Errorf("increment reply count: %w", err)
			}
		}
		if d.QuoteOf != 0 {
			quoted, err := resolveOriginal(ctx, q, d.QuoteOf)
			if err != nil {
				return fmt.Errorf("quote_tweet_id %d: %w", d.QuoteOf, err)
			}
			if err := s.checkShareable(ctx, q, authorID, quoted.AuthorID); err != nil {
				return err
			}
			// 原文在這之間被刪除時更新不到列
			if n, err := q.AddQuoteCount(ctx, store.AddQuoteCountParams{ID: quoted.ID, Delta: 1}); err != nil {
				return fmt.Errorf("increment quote count: %w", err)
			} else if n == 0 {
				return fmt.Errorf("quote_tweet_id %d: %w", d.QuoteOf, ErrNotFound)
			}
			t.QuotedTweetID, quotedUser = quoted.ID, quoted.AuthorID
		}
		if err := q.CreateTweet(ctx, store.CreateTweetParams{
			ID: t.ID, AuthorID: t.AuthorID, Text: t.Text, CreatedAt: t.CreatedAt,
			InReplyToTweetID: t.InReplyToTweetID, InReplyToUserID: t.InReplyToUserID, ConversationID: t.ConversationID,
			MentionUserIds: t.MentionUserIds, MentionRanges: t.MentionRanges, Hashtags: t.Hashtags,
			QuotedTweetID: t.QuotedTweetID,
		}); err != nil {
			return fmt.Errorf("insert tweet: %w", err)
		}
		if err := insertMedia(ctx, tx, t.ID, media); err != nil {
			return err
		}
		if pollLabels != nil {
			if err := insertPoll(ctx, q, t.ID, pollLabels, pollEnds); err != nil {
				return err
			}
		}
		mediaIDs := make([]int64, len(media))
		for i, m := range media {
			mediaIDs[i] = m.MediaID
			media[i].TweetID = t.ID
		}
		return s.enqueue(ctx, tx, eventID, authorID, &eventsv1.TweetCreated{
			EventId:          eventID,
			TweetId:          t.ID,
			AuthorId:         t.AuthorID,
			CreateTime:       timestamppb.New(t.CreatedAt),
			InReplyToTweetId: t.InReplyToTweetID,
			InReplyToUserId:  t.InReplyToUserID,
			ConversationId:   t.ConversationID,
			MentionedUserIds: mentioned,
			MediaIds:         mediaIDs,
			QuotedTweetId:    t.QuotedTweetID,
			QuotedUserId:     quotedUser,
		})
	})
	if err != nil {
		return View{}, err
	}
	if t.QuotedTweetID != 0 {
		// 附上被引用的貼文（客戶端直接顯示回傳的貼文）
		if vs, err := s.hydrate(ctx, store.New(s.pool), authorID, []store.Tweet{t}); err == nil && len(vs) == 1 {
			return vs[0], nil
		}
	}
	v := View{Tweet: t, Media: media}
	if pollLabels != nil {
		p := &Poll{EndsAt: pollEnds}
		for _, l := range pollLabels {
			p.Options = append(p.Options, PollOption{Label: l})
		}
		v.Poll = p
	}
	return v, nil
}

// Delete 刪除 callerID 自己的貼文，並發出 TweetDeleted。
// 回覆保留；刪除原文時其轉推一併刪除（不個別發事件）；刪除轉推時原文的轉推數減一。
func (s *Service) Delete(ctx context.Context, callerID, id int64) error {
	return s.delete(ctx, callerID, id)
}

// Remove 是管理者移除貼文（不檢查作者），效果與作者刪除相同。
func (s *Service) Remove(ctx context.Context, id int64) error {
	return s.delete(ctx, 0, id)
}

// delete 刪除貼文；callerID 為 0 時不檢查作者。
func (s *Service) delete(ctx context.Context, callerID, id int64) error {
	eventID, err := s.ids.Next()
	if err != nil {
		return fmt.Errorf("generate event id: %w", err)
	}
	now := s.now().UTC()
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		t, err := q.GetTweet(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get tweet: %w", err)
		}
		if callerID != 0 && t.AuthorID != callerID {
			return ErrPermissionDenied
		}
		// 同時刪除兩次時，後到的交易在這裡讀不到列 → NOT_FOUND，不會重複扣計數。
		if _, err := q.DeleteTweet(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("delete tweet: %w", err)
		}
		switch {
		case t.RetweetOfTweetID != 0:
			if _, err := q.AddRetweetCount(ctx, store.AddRetweetCountParams{ID: t.RetweetOfTweetID, Delta: -1}); err != nil {
				return fmt.Errorf("decrement retweet count: %w", err)
			}
		default:
			if _, err := q.DeleteRetweetsOf(ctx, id); err != nil {
				return fmt.Errorf("delete retweets: %w", err)
			}
		}
		if t.QuotedTweetID != 0 { // 原文已刪除時不會更新任何列
			if _, err := q.AddQuoteCount(ctx, store.AddQuoteCountParams{ID: t.QuotedTweetID, Delta: -1}); err != nil {
				return fmt.Errorf("decrement quote count: %w", err)
			}
		}
		if t.InReplyToTweetID != 0 { // 被回覆的貼文已刪除時不會更新任何列
			if err := q.AddReplyCount(ctx, store.AddReplyCountParams{ID: t.InReplyToTweetID, Delta: -1}); err != nil {
				return fmt.Errorf("decrement reply count: %w", err)
			}
		}
		return s.enqueue(ctx, tx, eventID, t.AuthorID, &eventsv1.TweetDeleted{
			EventId: eventID, TweetId: id, AuthorId: t.AuthorID, DeleteTime: timestamppb.New(now),
		})
	})
}

// Page 是一頁貼文。
type Page struct {
	Tweets        []View
	NextPageToken string
	// 作者釘選的貼文（只有 ListByAuthor 的第一頁、不含回覆時提供）。
	Pinned *View
}

// ListByAuthor 回傳作者的貼文（含轉推），最新在前。
func (s *Service) ListByAuthor(ctx context.Context, viewer, authorID int64, includeReplies bool, pageSize int32, pageToken string) (Page, error) {
	return s.ListByAuthorFiltered(ctx, viewer, authorID, AuthorFilter{IncludeReplies: includeReplies}, pageSize, pageToken)
}

// AuthorFilter 選擇個人頁的分頁：預設只有貼文（不含回覆）。
type AuthorFilter struct {
	IncludeReplies bool
	// MediaOnly：附有媒體的貼文（含回覆、不含轉推），不提供釘選。
	MediaOnly bool
}

// ListByAuthorFiltered 回傳 authorID 的貼文，最新在前；第一頁且是預設分頁時附上釘選的貼文。
func (s *Service) ListByAuthorFiltered(ctx context.Context, viewer, authorID int64, f AuthorFilter, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	q := store.New(s.pool)
	if viewer != 0 && viewer != authorID {
		if blocked, err := q.BlockedEitherWay(ctx, store.BlockedEitherWayParams{A: viewer, B: authorID}); err != nil {
			return Page{}, fmt.Errorf("check block: %w", err)
		} else if blocked {
			return Page{}, ErrBlocked
		}
	}
	if err := s.checkCanSee(ctx, q, viewer, authorID); errors.Is(err, errSuspended) {
		return Page{}, nil
	} else if err != nil {
		return Page{}, err
	}
	var rows []store.Tweet
	switch {
	case f.MediaOnly:
		rows, err = q.ListUserMediaTweets(ctx, store.ListUserMediaTweetsParams{AuthorID: authorID, BeforeID: cursor, MaxRows: limit + 1})
	case f.IncludeReplies:
		rows, err = q.ListUserTweets(ctx, store.ListUserTweetsParams{AuthorID: authorID, BeforeID: cursor, MaxRows: limit + 1})
	default:
		rows, err = q.ListUserPosts(ctx, store.ListUserPostsParams{AuthorID: authorID, BeforeID: cursor, MaxRows: limit + 1})
	}
	if err != nil {
		return Page{}, fmt.Errorf("list user tweets: %w", err)
	}
	page, err := s.tweetPage(ctx, viewer, rows, limit, func(t store.Tweet) int64 { return t.ID })
	if err != nil || f.IncludeReplies || f.MediaOnly || pageToken != "" {
		return page, err
	}
	page.Pinned, err = s.pinnedOf(ctx, q, viewer, authorID)
	return page, err
}

// ListQuotes 回傳引用 tweetID 的貼文，最新在前。
func (s *Service) ListQuotes(ctx context.Context, viewer, tweetID int64, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, math.MaxInt64)
	if err != nil {
		return Page{}, err
	}
	if err := s.checkTweetVisible(ctx, store.New(s.pool), viewer, tweetID); err != nil {
		return Page{}, err
	}
	rows, err := store.New(s.pool).ListQuotes(ctx, store.ListQuotesParams{TweetID: tweetID, BeforeID: cursor, MaxRows: limit + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list quotes: %w", err)
	}
	return s.tweetPage(ctx, viewer, rows, limit, func(t store.Tweet) int64 { return t.ID })
}

// ListReplies 回傳 tweetID 的直接回覆，最早在前。
func (s *Service) ListReplies(ctx context.Context, viewer, tweetID int64, pageSize int32, pageToken string) (Page, error) {
	limit, cursor, err := pageArgs(pageSize, pageToken, 0)
	if err != nil {
		return Page{}, err
	}
	if err := s.checkTweetVisible(ctx, store.New(s.pool), viewer, tweetID); err != nil {
		return Page{}, err
	}
	rows, err := store.New(s.pool).ListReplies(ctx, store.ListRepliesParams{TweetID: tweetID, AfterID: cursor, MaxRows: limit + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list replies: %w", err)
	}
	return s.tweetPage(ctx, viewer, rows, limit, func(t store.Tweet) int64 { return t.ID })
}

// tweetPage 截斷多取的一筆並組出 View；有多的就以本頁最後一筆的游標作為下一頁 token。
// 游標以 hydrate 前的列計算，因此即使本頁有被略過的列（原文已刪除的轉推），分頁仍正確。
func (s *Service) tweetPage(ctx context.Context, viewer int64, rows []store.Tweet, limit int32, cursorOf func(store.Tweet) int64) (Page, error) {
	var next string
	if len(rows) > int(limit) {
		rows = rows[:limit]
		next = pagetoken.Encode(pageTokenPrefix, cursorOf(rows[len(rows)-1]))
	}
	views, err := s.hydrate(ctx, store.New(s.pool), viewer, rows)
	if err != nil {
		return Page{}, err
	}
	return Page{Tweets: views, NextPageToken: next}, nil
}

// RecentIDsByAuthors 回傳每位作者最新的貼文 ID（含轉推、不含回覆，最新在前）；沒有貼文的作者不會出現。
func (s *Service) RecentIDsByAuthors(ctx context.Context, authorIDs []int64, perAuthor int32) (map[int64][]int64, error) {
	if len(authorIDs) > MaxRecentUsers {
		return nil, fmt.Errorf("%w: at most %d user ids", ErrInvalidArgument, MaxRecentUsers)
	}
	if perAuthor < 1 || perAuthor > MaxRecentPerUser {
		return nil, fmt.Errorf("%w: limit_per_user must be 1-%d", ErrInvalidArgument, MaxRecentPerUser)
	}
	out := map[int64][]int64{}
	if len(authorIDs) == 0 {
		return out, nil
	}
	rows, err := store.New(s.pool).RecentPostIDsByAuthors(ctx, store.RecentPostIDsByAuthorsParams{AuthorIds: authorIDs, PerAuthor: perAuthor})
	if err != nil {
		return nil, fmt.Errorf("recent ids: %w", err)
	}
	for _, r := range rows {
		out[r.AuthorID] = append(out[r.AuthorID], r.ID)
	}
	return out, nil
}

// Get 取得單則貼文。原文已刪除的轉推視為不存在。
func (s *Service) Get(ctx context.Context, viewer, id int64) (View, error) {
	q := store.New(s.pool)
	t, err := q.GetTweet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, ErrNotFound
	}
	if err != nil {
		return View{}, fmt.Errorf("get tweet: %w", err)
	}
	vs, err := s.hydrate(ctx, q, viewer, []store.Tweet{t})
	if err != nil {
		return View{}, err
	}
	if len(vs) == 0 {
		// 看不到的受保護貼文要與不存在區分（客戶端顯示「這則貼文受到保護」）
		if err := s.checkTweetVisible(ctx, q, viewer, id); err != nil {
			return View{}, err
		}
		return View{}, ErrNotFound
	}
	return vs[0], nil
}

// BatchGet 依 ids 順序回傳找得到的貼文；重複的 ID 只回傳一次。
func (s *Service) BatchGet(ctx context.Context, viewer int64, ids []int64) ([]View, error) {
	if len(ids) > MaxBatchSize {
		return nil, fmt.Errorf("%w: at most %d ids", ErrInvalidArgument, MaxBatchSize)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	q := store.New(s.pool)
	rows, err := q.GetTweetsByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get tweets: %w", err)
	}
	byID := make(map[int64]store.Tweet, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	ordered := make([]store.Tweet, 0, len(rows))
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			ordered = append(ordered, t)
			delete(byID, id)
		}
	}
	return s.hydrate(ctx, q, viewer, ordered)
}

// resolveOriginal 取得貼文；是轉推時改為原文。
func resolveOriginal(ctx context.Context, q *store.Queries, id int64) (store.Tweet, error) {
	t, err := q.GetTweet(ctx, id)
	if err == nil && t.RetweetOfTweetID != 0 {
		t, err = q.GetTweet(ctx, t.RetweetOfTweetID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Tweet{}, ErrNotFound
	}
	if err != nil {
		return store.Tweet{}, fmt.Errorf("get tweet: %w", err)
	}
	return t, nil
}

func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, eventID, actorID int64, ev proto.Message) error {
	return outbox.Enqueue(ctx, tx, outbox.Message{
		ID:    eventID,
		Topic: TopicTweetEvents,
		Key:   []byte(strconv.FormatInt(actorID, 10)),
		Event: ev,
	})
}

const pageTokenPrefix = "tw1:"

// pageArgs 驗證分頁參數；沒有 token 時游標為 start。
func pageArgs(pageSize int32, pageToken string, start int64) (limit int32, cursor int64, err error) {
	switch {
	case pageSize == 0:
		pageSize = DefaultPageSize
	case pageSize < 0 || pageSize > MaxPageSize:
		return 0, 0, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	if pageToken == "" {
		return pageSize, start, nil
	}
	cursor, err = pagetoken.Decode(pageTokenPrefix, pageToken)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return pageSize, cursor, nil
}

func validateText(text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: text is empty", ErrInvalidArgument)
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("%w: text is not valid UTF-8", ErrInvalidArgument)
	}
	if n := utf8.RuneCountInString(text); n > MaxTextLen {
		return fmt.Errorf("%w: text has %d characters, max %d", ErrInvalidArgument, n, MaxTextLen)
	}
	return nil
}
