package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/migrations"
)

func TestShortName(t *testing.T) {
	for in, want := range map[string]string{
		"gateway twitterlike.auth.v1.AuthService/Register":  "AuthService/Register",
		"twitterlike.graph.v1.GraphService/ListFollowerIds": "GraphService/ListFollowerIds",
		"publish TweetCreated":                              "publish TweetCreated",
	} {
		if got := shortName(in); got != want {
			t.Errorf("shortName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTicks(t *testing.T) {
	ts := ticks(637_000)
	if len(ts) < 4 || len(ts) > 8 || ts[0].Label != "0µs" || ts[1].Label != "100ms" {
		t.Errorf("ticks = %+v", ts)
	}
}

func TestPages(t *testing.T) {
	if testing.Short() {
		t.Skip("需要 Docker")
	}
	ctx := context.Background()
	svc := service.New(pgtest.New(t, migrations.FS), "http://board.test", time.Minute)
	run, err := svc.StartRun(ctx, 1, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	fr, err := svc.StartFeature(ctx, service.FeatureStart{RunID: run.ID, TestName: "TestA", Domain: "貼文", Title: "發文 <b>", TraceID: []byte("aaaaaaaaaaaaaaaa")})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportStep(ctx, service.Step{FeatureResultID: fr, Seq: 1, Name: "發文", SpanID: []byte("step0001"), Status: service.StatusPassed, Start: time.Now()}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(svc).Register(mux)

	for path, want := range map[string]string{
		"/":                  "發文 &lt;b&gt;",
		"/?env=staging":      "還沒有執行紀錄",
		"/runs/1":            "執行 #1",
		"/results/1":         "TestA",
		"/static/tokens.css": "--background",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s: %d, body does not contain %q", path, rec.Code, want)
		}
	}
	for _, path := range []string{"/runs/99", "/results/99", "/runs/x"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, rec.Code)
		}
	}
}
