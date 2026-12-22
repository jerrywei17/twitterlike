// Package handler 把 TestboardService 的 Connect RPC 轉給 service。
package handler

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	testboardv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1/testboardv1connect"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

type Handler struct {
	svc *service.Service
}

var _ testboardv1connect.TestboardServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) StartRun(ctx context.Context, req *testboardv1.StartRunRequest) (*testboardv1.StartRunResponse, error) {
	r, err := h.svc.StartRun(ctx, int16(req.GetEnv()), req.GetFilter(), req.GetVersions(), req.GetTriggeredBy())
	if err != nil {
		return nil, toConnect(err)
	}
	return &testboardv1.StartRunResponse{RunId: r.ID, Url: h.svc.RunURL(r.ID)}, nil
}

func (h *Handler) FinishRun(ctx context.Context, req *testboardv1.FinishRunRequest) (*testboardv1.FinishRunResponse, error) {
	if _, err := h.svc.FinishRun(ctx, req.GetRunId()); err != nil {
		return nil, toConnect(err)
	}
	run, err := h.getRun(ctx, req.GetRunId())
	if err != nil {
		return nil, err
	}
	return &testboardv1.FinishRunResponse{Run: run}, nil
}

func (h *Handler) GetRun(ctx context.Context, req *testboardv1.GetRunRequest) (*testboardv1.GetRunResponse, error) {
	run, err := h.getRun(ctx, req.GetRunId())
	if err != nil {
		return nil, err
	}
	return &testboardv1.GetRunResponse{Run: run}, nil
}

func (h *Handler) StartFeature(ctx context.Context, req *testboardv1.StartFeatureRequest) (*testboardv1.StartFeatureResponse, error) {
	id, err := h.svc.StartFeature(ctx, service.FeatureStart{
		RunID: req.GetRunId(), TestName: req.GetTestName(), Domain: req.GetDomain(), Title: req.GetTitle(),
		TraceID: req.GetTraceId(), Start: timeOrZero(req.GetStartTime()),
	})
	if err != nil {
		return nil, toConnect(err)
	}
	return &testboardv1.StartFeatureResponse{FeatureResultId: id}, nil
}

func (h *Handler) ReportStep(ctx context.Context, req *testboardv1.ReportStepRequest) (*testboardv1.ReportStepResponse, error) {
	err := h.svc.ReportStep(ctx, service.Step{
		FeatureResultID: req.GetFeatureResultId(), Seq: req.GetSeq(), Name: req.GetName(), SpanID: req.GetSpanId(),
		Status: int16(req.GetStatus()), Start: timeOrZero(req.GetStartTime()), Duration: req.GetDuration().AsDuration(),
		Failure: req.GetFailure(),
	})
	if err != nil {
		return nil, toConnect(err)
	}
	return &testboardv1.ReportStepResponse{}, nil
}

func (h *Handler) FinishFeature(ctx context.Context, req *testboardv1.FinishFeatureRequest) (*testboardv1.FinishFeatureResponse, error) {
	err := h.svc.FinishFeature(ctx, req.GetFeatureResultId(), int16(req.GetStatus()), req.GetDuration().AsDuration(), req.GetFailure())
	if err != nil {
		return nil, toConnect(err)
	}
	return &testboardv1.FinishFeatureResponse{}, nil
}

func (h *Handler) getRun(ctx context.Context, id int64) (*testboardv1.Run, error) {
	r, fs, err := h.svc.GetRun(ctx, id)
	if err != nil {
		return nil, toConnect(err)
	}
	out := runToProto(r)
	out.Url = h.svc.RunURL(r.ID)
	for _, f := range fs {
		out.Features = append(out.Features, &testboardv1.FeatureResult{
			Id: f.ID, TestName: f.TestName, Domain: f.Domain, Title: f.Title,
			Status:   testboardv1.Status(f.Status),
			Duration: durationpb.New(time.Duration(f.DurationUs) * time.Microsecond),
			Failure:  f.Failure,
		})
	}
	return out, nil
}

func runToProto(r store.Run) *testboardv1.Run {
	out := &testboardv1.Run{
		Id: r.ID, Env: testboardv1.Env(r.Env), Filter: r.Filter, Status: testboardv1.Status(r.Status),
		StartTime: timestamppb.New(r.StartedAt),
	}
	if r.FinishedAt.Valid {
		out.FinishTime = timestamppb.New(r.FinishedAt.Time)
	}
	return out
}

func timeOrZero(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

func toConnect(err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrFinished):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return err
	}
}
