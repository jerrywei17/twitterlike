package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/migrations"
)

func newService(t *testing.T, grace time.Duration) *Service {
	t.Helper()
	if testing.Short() {
		t.Skip("需要 Docker")
	}
	return New(pgtest.New(t, migrations.FS), "http://board.test/", grace)
}

var (
	traceA = []byte("aaaaaaaaaaaaaaaa")
	traceB = []byte("bbbbbbbbbbbbbbbb")
	stepA  = []byte("step0001")
)

func TestRunLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, time.Hour)

	run, err := svc.StartRun(ctx, 1, "", map[string]string{"tweet": "abc"}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.RunURL(run.ID); got != "http://board.test/runs/1" {
		t.Errorf("RunURL = %q", got)
	}
	fr, err := svc.StartFeature(ctx, FeatureStart{RunID: run.ID, TestName: "TestA", Domain: "貼文", Title: "A", TraceID: traceA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartFeature(ctx, FeatureStart{RunID: run.ID, TestName: "TestB", TraceID: make([]byte, 16)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("zero trace id: err = %v, want ErrInvalid", err)
	}
	if err := svc.ReportStep(ctx, Step{FeatureResultID: fr, Seq: 1, Name: "發文", SpanID: stepA, Status: StatusFailed, Start: time.Now(), Failure: "boom"}); err != nil {
		t.Fatal(err)
	}

	// 只保留已登記 trace 的 span；重送同一個 span 不重複。
	in := []SpanIn{
		{TraceID: traceA, SpanID: []byte("span0001"), ParentSpanID: stepA, Service: "gateway", Kind: 2, Name: "x", StartUs: 1, EndUs: 2, Attrs: map[string]any{"k": "v"}},
		{TraceID: traceA, SpanID: []byte("span0001"), ParentSpanID: stepA, Service: "gateway", Kind: 2, Name: "x", StartUs: 1, EndUs: 2},
		{TraceID: traceB, SpanID: []byte("span0002"), Service: "tweet", Kind: 2, Name: "y"},
	}
	if n, err := svc.IngestSpans(ctx, in); err != nil || n != 2 {
		t.Fatalf("IngestSpans = %d, %v; want 2 accepted (one duplicate ignored by the database)", n, err)
	}

	if err := svc.FinishFeature(ctx, fr, StatusFailed, time.Second, "步驟 1 失敗"); err != nil {
		t.Fatal(err)
	}
	done, err := svc.FinishRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != StatusFailed || !done.FinishedAt.Valid {
		t.Errorf("run status = %d finished = %v, want failed and finished", done.Status, done.FinishedAt.Valid)
	}
	if _, err := svc.StartFeature(ctx, FeatureStart{RunID: run.ID, TestName: "TestC", TraceID: traceB}); !errors.Is(err, ErrFinished) {
		t.Errorf("start feature after finish: err = %v, want ErrFinished", err)
	}

	v, err := svc.Trace(ctx, fr, false)
	if err != nil {
		t.Fatal(err)
	}
	if v.Spans != 1 || len(v.Rows) != 2 || v.Rows[0].Kind != "step" || v.Rows[1].Depth != 1 {
		t.Errorf("trace = %d spans, rows %+v", v.Spans, v.Rows)
	}

	ov, err := svc.Overview(ctx, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Domains) != 1 || ov.Domains[0].Features[0].Cells[0].Status != StatusFailed || ov.Domains[0].Features[0].Services[0] != "gateway" {
		t.Errorf("overview = %+v", ov)
	}
}

func TestSpansAfterGraceAreDropped(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, 0)
	run, err := svc.StartRun(ctx, 1, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	fr, err := svc.StartFeature(ctx, FeatureStart{RunID: run.ID, TestName: "TestA", TraceID: traceA})
	if err != nil {
		t.Fatal(err)
	}
	span := []SpanIn{{TraceID: traceA, SpanID: []byte("span0001"), Service: "s", Kind: 2, Name: "x"}}
	if n, _ := svc.IngestSpans(ctx, span); n != 1 {
		t.Fatalf("while running: accepted %d, want 1", n)
	}
	if err := svc.FinishFeature(ctx, fr, StatusPassed, time.Second, ""); err != nil {
		t.Fatal(err)
	}
	span[0].SpanID = []byte("span0002")
	if n, _ := svc.IngestSpans(ctx, span); n != 0 {
		t.Errorf("after grace: accepted %d, want 0", n)
	}
}
