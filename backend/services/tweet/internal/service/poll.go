package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/libs/tombstone"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	MinPollOptions   = 2
	MaxPollOptions   = 4
	MaxPollOptionLen = 25
	MinPollDuration  = 5 * time.Minute
	MaxPollDuration  = 7 * 24 * time.Hour
)

var (
	// ErrPollClosed：投票已結束。
	ErrPollClosed = errors.New("poll has ended")
	// ErrAlreadyVoted：已經投過票。
	ErrAlreadyVoted = errors.New("already voted in this poll")
)

// PollInput 是發文時附加的投票。
type PollInput struct {
	Options         []string
	DurationMinutes int32
}

// Poll 是貼文的投票（含讀者的狀態）。
type Poll struct {
	Options []PollOption
	EndsAt  time.Time
	// 讀者投的選項（從 1 開始）；0 表示沒投過。
	Voted int
	// 讀者還不能看到各選項票數（沒投過、不是作者、尚未結束）。
	ResultsHidden bool
}

type PollOption struct {
	Label string
	Votes int64
}

// Closed 表示投票已結束。
func (p *Poll) Closed(now time.Time) bool { return !now.Before(p.EndsAt) }

// Total 是總票數。
func (p *Poll) Total() int64 {
	var n int64
	for _, o := range p.Options {
		n += o.Votes
	}
	return n
}

// validatePoll 檢查並正規化（去掉頭尾空白）投票選項，回傳選項與期間。
func validatePoll(p *PollInput) ([]string, time.Duration, error) {
	if len(p.Options) < MinPollOptions || len(p.Options) > MaxPollOptions {
		return nil, 0, fmt.Errorf("%w: a poll needs %d-%d options", ErrInvalidArgument, MinPollOptions, MaxPollOptions)
	}
	labels := make([]string, len(p.Options))
	for i, o := range p.Options {
		v := strings.TrimSpace(o)
		if v == "" || utf8.RuneCountInString(v) > MaxPollOptionLen || hasControl(v) {
			return nil, 0, fmt.Errorf("%w: poll options must be 1-%d characters without line breaks", ErrInvalidArgument, MaxPollOptionLen)
		}
		labels[i] = v
	}
	d := time.Duration(p.DurationMinutes) * time.Minute
	if d < MinPollDuration || d > MaxPollDuration {
		return nil, 0, fmt.Errorf("%w: poll duration must be between 5 minutes and 7 days", ErrInvalidArgument)
	}
	return labels, d, nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// insertPoll 在發文的交易中寫入投票。
func insertPoll(ctx context.Context, q *store.Queries, tweetID int64, labels []string, endsAt time.Time) error {
	if err := q.InsertPoll(ctx, store.InsertPollParams{TweetID: tweetID, EndsAt: endsAt}); err != nil {
		return fmt.Errorf("insert poll: %w", err)
	}
	if err := q.InsertPollOptions(ctx, store.InsertPollOptionsParams{TweetID: tweetID, Labels: labels}); err != nil {
		return fmt.Errorf("insert poll options: %w", err)
	}
	return nil
}

// pollsOf 回傳 ids 中有投票的貼文的投票（含 viewer 投的選項；結果是否隱藏由 pollView 決定）。
func pollsOf(ctx context.Context, q *store.Queries, viewer int64, ids []int64) (map[int64]*Poll, error) {
	out := map[int64]*Poll{}
	if len(ids) == 0 {
		return out, nil
	}
	ps, err := q.PollsAmong(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("polls: %w", err)
	}
	if len(ps) == 0 {
		return out, nil
	}
	withPoll := make([]int64, len(ps))
	for i, p := range ps {
		out[p.TweetID] = &Poll{EndsAt: p.EndsAt}
		withPoll[i] = p.TweetID
	}
	opts, err := q.PollOptionsAmong(ctx, withPoll)
	if err != nil {
		return nil, fmt.Errorf("poll options: %w", err)
	}
	for _, o := range opts {
		p := out[o.TweetID]
		p.Options = append(p.Options, PollOption{Label: o.Label, Votes: o.VoteCount})
	}
	if viewer > 0 {
		vs, err := q.PollVotesAmong(ctx, store.PollVotesAmongParams{UserID: viewer, TweetIds: withPoll})
		if err != nil {
			return nil, fmt.Errorf("poll votes: %w", err)
		}
		for _, v := range vs {
			out[v.TweetID].Voted = int(v.Position)
		}
	}
	return out, nil
}

// pollView 回傳 viewer 看到的投票：沒投過、不是作者且尚未結束時隱藏各選項票數（總票數保留）。
func pollView(p *Poll, authorID, viewer int64, now time.Time) *Poll {
	if p == nil {
		return nil
	}
	v := *p
	v.ResultsHidden = p.Voted == 0 && viewer != authorID && !p.Closed(now)
	return &v
}

// Vote 讓 viewer 在 tweetID（轉推時為原文）的投票中投 option（從 1 開始）。
func (s *Service) Vote(ctx context.Context, viewer, tweetID int64, option int32) (*Poll, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	var author int64
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tombstone.Guard(ctx, tx, viewer); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := resolveOriginal(ctx, q, tweetID)
		if err != nil {
			return err
		}
		tweetID = t.ID
		p, err := q.GetPollForVote(ctx, tweetID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: tweet has no poll", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("get poll: %w", err)
		}
		author = p.AuthorID
		if p.AuthorID == viewer {
			return fmt.Errorf("%w: cannot vote in your own poll", ErrPermissionDenied)
		}
		if err := s.checkAccess(ctx, q, viewer, p.AuthorID); err != nil {
			return err
		}
		if !now.Before(p.EndsAt) {
			return ErrPollClosed
		}
		if option < 1 || option > p.OptionCount {
			return fmt.Errorf("%w: option must be 1-%d", ErrInvalidArgument, p.OptionCount)
		}
		n, err := q.InsertPollVote(ctx, store.InsertPollVoteParams{TweetID: tweetID, UserID: viewer, Position: int16(option), CreatedAt: now})
		if err != nil {
			return fmt.Errorf("insert vote: %w", err)
		}
		if n == 0 {
			return ErrAlreadyVoted
		}
		return q.AddPollVote(ctx, store.AddPollVoteParams{TweetID: tweetID, Position: int16(option)})
	})
	if err != nil {
		return nil, err
	}
	ps, err := pollsOf(ctx, store.New(s.pool), viewer, []int64{tweetID})
	if err != nil {
		return nil, err
	}
	return pollView(ps[tweetID], author, viewer, now), nil
}
