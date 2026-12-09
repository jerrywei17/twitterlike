package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/services/tweet/internal/store"
)

const (
	// PollEndedInterval 是檢查已結束投票的間隔。
	PollEndedInterval = 15 * time.Second
	// pollEndedBatch 是每個交易處理的投票數。
	pollEndedBatch = 20
	// MaxPollEndedVoters 是一個 PollEnded 事件最多帶的投票者數；更多時分成多個事件。
	MaxPollEndedVoters = 1000
)

// EmitEndedPolls 為已結束、尚未發出事件的投票發出 PollEnded（最多 pollEndedBatch 個），回傳處理的投票數。
func (s *Service) EmitEndedPolls(ctx context.Context) (int, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	var n int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		polls, err := q.ClaimEndedPolls(ctx, store.ClaimEndedPollsParams{Now: now, MaxRows: pollEndedBatch})
		if err != nil {
			return fmt.Errorf("claim ended polls: %w", err)
		}
		n = len(polls)
		for _, p := range polls {
			if err := s.emitPollEnded(ctx, tx, p); err != nil {
				return err
			}
			if err := q.MarkPollEndedEvent(ctx, store.MarkPollEndedEventParams{TweetID: p.TweetID, At: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
				return fmt.Errorf("mark poll ended: %w", err)
			}
		}
		return nil
	})
	return n, err
}

func (s *Service) emitPollEnded(ctx context.Context, tx pgx.Tx, p store.ClaimEndedPollsRow) error {
	q := store.New(tx)
	var after int64
	for first := true; ; first = false {
		voters, err := q.PollVoterIDsAfter(ctx, store.PollVoterIDsAfterParams{TweetID: p.TweetID, AfterID: after, MaxRows: MaxPollEndedVoters})
		if err != nil {
			return fmt.Errorf("poll voters: %w", err)
		}
		// 沒有人投票時仍發出一個事件（通知作者）
		if len(voters) == 0 && !first {
			return nil
		}
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if err := s.enqueue(ctx, tx, id, p.AuthorID, &eventsv1.PollEnded{
			EventId: id, TweetId: p.TweetID, AuthorId: p.AuthorID, EndTime: timestamppb.New(p.EndsAt), VoterIds: voters,
		}); err != nil {
			return err
		}
		if len(voters) < MaxPollEndedVoters {
			return nil
		}
		after = voters[len(voters)-1]
	}
}

// RunPollEndedNotifier 定期發出投票結束事件，直到 ctx 結束。錯誤只記錄，下一輪重試。
func (s *Service) RunPollEndedNotifier(ctx context.Context) error {
	t := time.NewTicker(PollEndedInterval)
	defer t.Stop()
	for {
		for {
			n, err := s.EmitEndedPolls(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.ErrorContext(ctx, "emit ended polls", "error", err)
				}
				break
			}
			if n < pollEndedBatch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
