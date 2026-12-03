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

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/pgxutil"
	"github.com/twitterlike/backend/libs/tombstone"
	"github.com/twitterlike/backend/services/tweet/internal/store"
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

// Edit 修改 callerID 自己貼文的文字，保留之前的版本，並發出 TweetEdited。文字不變時不算一次編輯。
func (s *Service) Edit(ctx context.Context, callerID, id int64, text string) (View, error) {
	mentionIDs, mentionRanges, mentioned, err := s.resolveMentions(ctx, text)
	if err != nil {
		return View{}, err
	}
	if mentionIDs == nil {
		mentionIDs, mentionRanges = []int64{}, []int32{}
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
		hasMedia, err := q.TweetHasMedia(ctx, id)
		if err != nil {
			return fmt.Errorf("check media: %w", err)
		}
		if hasMedia && strings.TrimSpace(text) == "" {
			text = ""
		} else if err := validateText(text); err != nil {
			return err
		}
		if text == t.Text {
			return nil
		}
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
		// 新增的提及才通知；被回覆者、被引用者已有 REPLY／QUOTE 通知
		skip := append(slices.Clone(t.MentionUserIds), t.InReplyToUserID)
		if t.QuotedTweetID != 0 {
			if quoted, err := q.GetTweet(ctx, t.QuotedTweetID); err == nil {
				skip = append(skip, quoted.AuthorID)
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("get quoted tweet: %w", err)
			}
		}
		var added []int64
		for _, u := range mentioned {
			if !slices.Contains(skip, u) {
				added = append(added, u)
			}
		}
		return s.enqueue(ctx, tx, eventID, callerID, &eventsv1.TweetEdited{
			EventId: eventID, TweetId: id, AuthorId: callerID, EditTime: timestamppb.New(now), NewlyMentionedUserIds: added,
		})
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, callerID, id)
}

// Version 是貼文的一個版本。
type Version struct {
	Text      string
	CreatedAt time.Time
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
	current := Version{Text: t.Text, CreatedAt: t.CreatedAt}
	if t.EditedAt.Valid {
		current.CreatedAt = t.EditedAt.Time
	}
	rows, err := store.New(s.pool).ListTweetEdits(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("list edits: %w", err)
	}
	out := make([]Version, 0, len(rows)+1)
	out = append(out, current)
	for _, r := range rows {
		out = append(out, Version{Text: r.Text, CreatedAt: r.CreatedAt})
	}
	return out, nil
}
