// Package service 是 testboard 的核心：記錄 API 回歸測試的執行、功能、步驟，
// 並保留屬於這些功能（trace）的 span。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	testboardv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid argument")
	// ErrFinished 表示執行已結束，不能再加入功能。
	ErrFinished = errors.New("run already finished")
)

// 狀態值與 twitterlike.testboard.v1.Status 相同，存進資料庫的 SMALLINT。
const (
	StatusRunning = int16(testboardv1.Status_STATUS_RUNNING)
	StatusPassed  = int16(testboardv1.Status_STATUS_PASSED)
	StatusFailed  = int16(testboardv1.Status_STATUS_FAILED)
	StatusSkipped = int16(testboardv1.Status_STATUS_SKIPPED)
)

type Service struct {
	pool      *pgxpool.Pool
	q         *store.Queries
	publicURL string
	grace     time.Duration
}

// New 建立 Service。publicURL 是 testboard 網頁的網址（產生執行的連結）；
// grace 是功能結束後仍接收它的 span 的時間（非同步處理可能較晚結束）。
func New(pool *pgxpool.Pool, publicURL string, grace time.Duration) *Service {
	return &Service{pool: pool, q: store.New(pool), publicURL: strings.TrimRight(publicURL, "/"), grace: grace}
}

// RunURL 是一次執行在網頁上的網址。
func (s *Service) RunURL(id int64) string { return fmt.Sprintf("%s/runs/%d", s.publicURL, id) }

func (s *Service) StartRun(ctx context.Context, env int16, filter string, versions map[string]string, triggeredBy string) (store.Run, error) {
	if env != int16(testboardv1.Env_ENV_LOCAL) && env != int16(testboardv1.Env_ENV_STAGING) {
		return store.Run{}, fmt.Errorf("%w: env is required", ErrInvalid)
	}
	if versions == nil {
		versions = map[string]string{}
	}
	v, err := json.Marshal(versions)
	if err != nil {
		return store.Run{}, err
	}
	return s.q.CreateRun(ctx, store.CreateRunParams{Env: env, Filter: filter, TriggeredBy: triggeredBy, Versions: v})
}

func (s *Service) FinishRun(ctx context.Context, id int64) (store.Run, error) {
	r, err := s.q.FinishRun(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Service) GetRun(ctx context.Context, id int64) (store.Run, []store.ListFeatureResultsRow, error) {
	r, err := s.q.GetRun(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil, ErrNotFound
	}
	if err != nil {
		return r, nil, err
	}
	fs, err := s.q.ListFeatureResults(ctx, id)
	return r, fs, err
}

// FeatureStart 是一個功能開始時登記的資料。
type FeatureStart struct {
	RunID    int64
	TestName string
	Domain   string
	Title    string
	TraceID  []byte
	Start    time.Time
}

// StartFeature 登記一個功能與它的 trace ID，回傳功能結果的 ID。
func (s *Service) StartFeature(ctx context.Context, f FeatureStart) (int64, error) {
	if len(f.TraceID) != 16 || isZero(f.TraceID) {
		return 0, fmt.Errorf("%w: trace_id must be 16 non-zero bytes", ErrInvalid)
	}
	if f.TestName == "" {
		return 0, fmt.Errorf("%w: test_name is required", ErrInvalid)
	}
	if f.Start.IsZero() {
		f.Start = time.Now()
	}
	var id int64
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		run, err := q.GetRun(ctx, f.RunID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if run.FinishedAt.Valid {
			return ErrFinished
		}
		feat, err := q.UpsertFeature(ctx, store.UpsertFeatureParams{TestName: f.TestName, Domain: f.Domain, Title: f.Title})
		if err != nil {
			return err
		}
		id, err = q.CreateFeatureResult(ctx, store.CreateFeatureResultParams{RunID: f.RunID, FeatureID: feat.ID, TraceID: f.TraceID, StartedAt: f.Start})
		return err
	})
	return id, err
}

// Step 是一個已結束的步驟。
type Step struct {
	FeatureResultID int64
	Seq             int32
	Name            string
	SpanID          []byte
	Status          int16
	Start           time.Time
	Duration        time.Duration
	Failure         string
}

func (s *Service) ReportStep(ctx context.Context, st Step) error {
	if len(st.SpanID) != 8 || st.Seq < 1 {
		return fmt.Errorf("%w: span_id must be 8 bytes and seq >= 1", ErrInvalid)
	}
	if _, err := s.featureResult(ctx, st.FeatureResultID); err != nil {
		return err
	}
	return s.q.UpsertStep(ctx, store.UpsertStepParams{
		FeatureResultID: st.FeatureResultID, Seq: st.Seq, Name: st.Name, SpanID: st.SpanID,
		Status: st.Status, StartedAt: st.Start, DurationUs: st.Duration.Microseconds(), Failure: st.Failure,
	})
}

func (s *Service) FinishFeature(ctx context.Context, id int64, status int16, d time.Duration, failure string) error {
	if status != StatusPassed && status != StatusFailed && status != StatusSkipped {
		return fmt.Errorf("%w: status must be passed, failed or skipped", ErrInvalid)
	}
	if _, err := s.featureResult(ctx, id); err != nil {
		return err
	}
	return s.q.FinishFeatureResult(ctx, store.FinishFeatureResultParams{
		ID: id, Status: status, DurationUs: d.Microseconds(), Failure: failure, GraceSeconds: s.grace.Seconds(),
	})
}

func (s *Service) featureResult(ctx context.Context, id int64) (store.GetFeatureResultRow, error) {
	r, err := s.q.GetFeatureResult(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func isZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}
