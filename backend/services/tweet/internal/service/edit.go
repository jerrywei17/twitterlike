package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	// EditWindow 是發文後可以編輯的時間。
	EditWindow = 30 * time.Minute
	// MaxEdits 是每則貼文最多的編輯次數。
	MaxEdits = 5
)

var (
	// ErrEditWindowClosed：已超過可編輯的時間。
	ErrEditWindowClosed = errors.New("tweet can no longer be edited")
	// ErrEditLimit：已達編輯次數上限。
	ErrEditLimit = errors.New("tweet has reached the edit limit")
)

// EditableUntil 是作者可以編輯 t 的期限；已用完次數或是轉推時為零值。
func EditableUntil(t store.Tweet) time.Time {
	if t.RetweetOfTweetID != 0 || t.EditCount >= MaxEdits {
		return time.Time{}
	}
	return t.CreatedAt.Add(EditWindow)
}

// Edit 修改 callerID 自己貼文的文字（媒體不變）。見 EditTweet。
func (s *Service) Edit(ctx context.Context, callerID, id int64, text string) (View, error) {
	return s.EditTweet(ctx, callerID, id, text, nil)
}

// EditTweet 修改 callerID 自己的貼文，保留之前的版本，並發出 TweetEdited。
// media 為 nil 時媒體不變；否則換成 *media：目前媒體的一部分（依原順序），接著新的媒體。
// 文字與媒體都沒變時不算一次編輯（只更新替代文字）。
func (s *Service) EditTweet(ctx context.Context, callerID, id int64, text string, media *[]MediaInput) (View, error) {
	mentionIDs, mentionRanges, mentioned, err := s.resolveMentions(ctx, text)
	if err != nil {
		return View{}, err
	}
	if mentionIDs == nil {
		mentionIDs, mentionRanges = []int64{}, []int32{}
	}
	// 先在交易外確認新加入的媒體（呼叫 media 服務），交易中再確認目前的媒體沒有變。
	var plan *mediaPlan
	if media != nil {
		if plan, err = s.planMedia(ctx, store.New(s.pool), callerID, id, *media); err != nil {
			return View{}, err
		}
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return View{}, fmt.Errorf("generate event id: %w", err)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	err = pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, callerID); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := q.LockTweetForEdit(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock tweet: %w", err)
		}
		switch {
		case t.AuthorID != callerID:
			return ErrPermissionDenied
		case t.RetweetOfTweetID != 0:
			return fmt.Errorf("%w: retweets cannot be edited", ErrInvalidArgument)
		case t.EditCount >= MaxEdits:
			return ErrEditLimit
		case !now.Before(t.CreatedAt.Add(EditWindow)):
			return ErrEditWindowClosed
		}
		current, err := mediaOf(ctx, q, []int64{id})
		if err != nil {
			return err
		}
		mediaCount := len(current[id])
		mediaChanged := false
		if plan != nil {
			if !plan.basedOn(current[id]) {
				return fmt.Errorf("%w: the tweet's media changed, try again", ErrInvalidArgument)
			}
			if len(plan.added) > 0 {
				if poll, err := q.HasPoll(ctx, id); err != nil {
					return fmt.Errorf("check poll: %w", err)
				} else if poll {
					return fmt.Errorf("%w: a tweet cannot have both media and a poll", ErrInvalidArgument)
				}
			}
			mediaCount = len(plan.kept) + len(plan.added)
			mediaChanged = len(plan.removed) > 0 || len(plan.added) > 0
			// 替代文字：直接更新，不算一次編輯
			for _, k := range plan.kept {
				if err := q.UpdateMediaAltText(ctx, store.UpdateMediaAltTextParams{TweetID: id, MediaID: k.MediaID, AltText: k.AltText}); err != nil {
					return fmt.Errorf("update alt text: %w", err)
				}
			}
		}
		if mediaCount > 0 && strings.TrimSpace(text) == "" {
			text = ""
		} else if err := validateText(text); err != nil {
			return err
		}
		if text == t.Text && !mediaChanged {
			return nil
		}
		version := t.EditCount + 1
		since := t.CreatedAt
		if t.EditedAt.Valid {
			since = t.EditedAt.Time
		}
		if err := q.InsertTweetEdit(ctx, store.InsertTweetEditParams{TweetID: id, Seq: t.EditCount, Text: t.Text, CreatedAt: since}); err != nil {
			return fmt.Errorf("insert edit: %w", err)
		}
		if _, err := q.UpdateTweetText(ctx, store.UpdateTweetTextParams{
			ID: id, Text: text, MentionUserIds: mentionIDs, MentionRanges: mentionRanges, Hashtags: hashtagKeys(text),
			EditedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return fmt.Errorf("update tweet: %w", err)
		}
		var addedMedia []int64
		if plan != nil {
			if len(plan.removed) > 0 {
				if err := q.MarkMediaRemoved(ctx, store.MarkMediaRemovedParams{TweetID: id, MediaIds: plan.removed, Version: pgtype.Int2{Int16: version, Valid: true}}); err != nil {
					return fmt.Errorf("remove media: %w", err)
				}
			}
			// 新的媒體排在所有（含已移除的）媒體之後，舊版本的順序不受影響
			next := plan.nextPosition
			for i := range plan.added {
				plan.added[i].Position, plan.added[i].AddedIn = next, version
				next++
				addedMedia = append(addedMedia, plan.added[i].MediaID)
			}
			if err := insertMedia(ctx, tx, id, plan.added); err != nil {
				return err
			}
		}
		// 新增的提及才通知；被回覆者、被引用者已有 REPLY／QUOTE 通知
		skip := append(slices.Clone(t.MentionUserIds), t.InReplyToUserID)
		if t.QuotedTweetID != 0 {
			if quoted, err := q.GetTweet(ctx, t.QuotedTweetID); err == nil {
				skip = append(skip, quoted.AuthorID)
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("get quoted tweet: %w", err)
			}
		}
		var added, removed []int64
		for _, u := range mentioned {
			if !slices.Contains(skip, u) {
				added = append(added, u)
			}
		}
		for _, u := range t.MentionUserIds {
			if !slices.Contains(mentioned, u) && !slices.Contains(removed, u) {
				removed = append(removed, u)
			}
		}
		return s.enqueue(ctx, tx, eventID, callerID, &eventsv1.TweetEdited{
			EventId: eventID, TweetId: id, AuthorId: callerID, EditTime: timestamppb.New(now),
			NewlyMentionedUserIds: added, RemovedMentionedUserIds: removed, AddedMediaIds: addedMedia,
		})
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, callerID, id)
}

// mediaPlan 是編輯媒體的結果：保留的（含新的替代文字）、移除的、新加入的。
type mediaPlan struct {
	currentIDs   []int64 // 規劃時目前的媒體（依順序）
	kept         []MediaInput
	removed      []int64
	added        []store.TweetMedia
	nextPosition int16
}

func (p *mediaPlan) basedOn(current []store.TweetMedia) bool {
	ids := make([]int64, len(current))
	for i, m := range current {
		ids[i] = m.MediaID
	}
	return slices.Equal(ids, p.currentIDs)
}

// planMedia 比對要的媒體與目前的媒體：開頭是目前媒體的一部分（依原順序），之後是新的媒體（向 media 服務確認）。
func (s *Service) planMedia(ctx context.Context, q *store.Queries, callerID, id int64, want []MediaInput) (*mediaPlan, error) {
	if err := validateMediaInputs(want); err != nil {
		return nil, err
	}
	all, err := q.AllMediaOfTweet(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("media of tweet: %w", err)
	}
	p := &mediaPlan{}
	var current []store.TweetMedia
	for _, m := range all {
		if m.Position >= p.nextPosition {
			p.nextPosition = m.Position + 1
		}
		if !m.RemovedIn.Valid {
			current = append(current, m)
			p.currentIDs = append(p.currentIDs, m.MediaID)
		}
	}
	idx := map[int64]int{}
	for i, m := range current {
		idx[m.MediaID] = i
	}
	last := -1
	var newInputs []MediaInput
	var final []store.TweetMedia
	for _, w := range want {
		i, ok := idx[w.MediaID]
		if !ok {
			newInputs = append(newInputs, w)
			continue
		}
		if len(newInputs) > 0 || i <= last {
			return nil, fmt.Errorf("%w: existing media must keep their order and come before new media", ErrInvalidArgument)
		}
		last = i
		p.kept = append(p.kept, w)
		final = append(final, current[i])
	}
	for _, m := range current {
		if !slices.ContainsFunc(p.kept, func(k MediaInput) bool { return k.MediaID == m.MediaID }) {
			p.removed = append(p.removed, m.MediaID)
		}
	}
	if len(newInputs) > 0 {
		// 曾用在這則貼文（已移除）的媒體不能再加回來：主鍵衝突，與用在別的貼文相同
		if p.added, err = s.resolveMedia(ctx, callerID, newInputs); err != nil {
			return nil, err
		}
	}
	if err := checkMediaKinds(append(final, p.added...)); err != nil {
		return nil, err
	}
	return p, nil
}

// Version 是貼文的一個版本。
type Version struct {
	Text      string
	CreatedAt time.Time
	Media     []store.TweetMedia
}

// mediaAt 回傳版本 v 的媒體（依順序）。
func mediaAt(all []store.TweetMedia, v int16) []store.TweetMedia {
	var out []store.TweetMedia
	for _, m := range all {
		if m.AddedIn <= v && (!m.RemovedIn.Valid || m.RemovedIn.Int16 > v) {
			out = append(out, m)
		}
	}
	return out
}

// ListEdits 回傳貼文的所有版本，最新的在前；看得到貼文才能查看（同 Get）。轉推時列出原文的版本。
func (s *Service) ListEdits(ctx context.Context, viewer, id int64) ([]Version, error) {
	v, err := s.Get(ctx, viewer, id)
	if err != nil {
		return nil, err
	}
	t := v.Tweet
	if v.Original != nil {
		t = v.Original.Tweet
	}
	q := store.New(s.pool)
	all, err := q.AllMediaOfTweet(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("media of tweet: %w", err)
	}
	current := Version{Text: t.Text, CreatedAt: t.CreatedAt, Media: mediaAt(all, t.EditCount)}
	if t.EditedAt.Valid {
		current.CreatedAt = t.EditedAt.Time
	}
	rows, err := q.ListTweetEdits(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("list edits: %w", err)
	}
	out := make([]Version, 0, len(rows)+1)
	out = append(out, current)
	for _, r := range rows {
		out = append(out, Version{Text: r.Text, CreatedAt: r.CreatedAt, Media: mediaAt(all, r.Seq)})
	}
	return out, nil
}
