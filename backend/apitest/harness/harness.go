// Package harness 是 API 回歸測試（backend/apitest）的測試框架。
//
// 一個功能是一個 Go 測試，由幾個有名字的步驟組成：
//
//	func TestPostAppearsInFollowerHome(t *testing.T) {
//		f := harness.Feature(t, "貼文", "發文出現在追蹤者首頁")
//		var alice, bob *harness.User
//		f.Step("建立使用者", func(s *harness.S) { alice, bob = s.NewUser("alice"), s.NewUser("bob") })
//		f.Step("bob 追蹤 alice", func(s *harness.S) { s.Follow(bob, alice) })
//		...
//	}
//
// 每個功能有自己的 trace ID；每個步驟是這條 trace 上的一個 span，步驟中經 gateway 的呼叫都帶著
// 指向該步驟的 traceparent，因此各服務的 span 會掛在對應的步驟下。設定 TESTBOARD_URL 與
// TESTBOARD_RUN_ID 時（testboardctl 會設定），功能與步驟會回報給 testboard。
package harness

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	testboardv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1/testboardv1connect"
)

// 環境變數；testboardctl 依目標環境設定。
const (
	EnvGateway   = "GATEWAY_URL"      // 預設 http://localhost:8080
	EnvMailpit   = "MAILPIT_URL"      // 預設 http://localhost:8025
	EnvTestboard = "TESTBOARD_URL"    // 未設定時不回報
	EnvRunID     = "TESTBOARD_RUN_ID" // 未設定時不回報
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return strings.TrimRight(v, "/")
	}
	return def
}

// F 是一個功能（一個 Go 測試、一條 trace）。
type F struct {
	t       *testing.T
	traceID [16]byte
	start   time.Time
	seq     int32
	failure string // 第一個失敗的原因

	board testboardv1connect.TestboardServiceClient // nil 表示不回報
	frID  int64
}

// Feature 開始一個功能。domain 是領域（例如「貼文」），title 是功能名稱；testboard 以測試名稱跨執行識別功能。
func Feature(t *testing.T, domain, title string) *F {
	t.Helper()
	f := &F{t: t, start: time.Now()}
	_, _ = rand.Read(f.traceID[:])
	t.Logf("trace %s", hex.EncodeToString(f.traceID[:]))

	if url, run := os.Getenv(EnvTestboard), os.Getenv(EnvRunID); url != "" && run != "" {
		runID, err := strconv.ParseInt(run, 10, 64)
		if err != nil {
			t.Fatalf("%s=%q: %v", EnvRunID, run, err)
		}
		f.board = testboardv1connect.NewTestboardServiceClient(httpClient, strings.TrimRight(url, "/"))
		resp, err := f.board.StartFeature(context.Background(), &testboardv1.StartFeatureRequest{
			RunId: runID, TestName: t.Name(), Domain: domain, Title: title,
			TraceId: f.traceID[:], StartTime: timestamppb.New(f.start),
		})
		if err != nil {
			t.Fatalf("testboard StartFeature: %v", err)
		}
		f.frID = resp.GetFeatureResultId()
	}
	t.Cleanup(f.finish)
	return f
}

func (f *F) finish() {
	if f.board == nil {
		return
	}
	status := testboardv1.Status_STATUS_PASSED
	switch {
	case f.t.Skipped():
		status = testboardv1.Status_STATUS_SKIPPED
	case f.t.Failed():
		status = testboardv1.Status_STATUS_FAILED
	}
	failure := f.failure
	if status == testboardv1.Status_STATUS_FAILED && failure == "" {
		failure = "測試失敗（見 go test 輸出）"
	}
	_, err := f.board.FinishFeature(context.Background(), &testboardv1.FinishFeatureRequest{
		FeatureResultId: f.frID, Status: status, Duration: durationpb.New(time.Since(f.start)), Failure: failure,
	})
	if err != nil {
		f.t.Logf("testboard FinishFeature: %v", err)
	}
}

// Step 執行一個步驟。步驟失敗（s.Fatalf）時這個功能就此結束，之後的步驟不會執行。
func (f *F) Step(name string, fn func(s *S)) {
	f.t.Helper()
	f.seq++
	s := &S{f: f, name: name}
	_, _ = rand.Read(s.spanID[:])
	s.ctx = context.WithValue(context.Background(), stepKey{}, s)
	start := time.Now()
	wasFailed := f.t.Failed()
	defer func() {
		status := testboardv1.Status_STATUS_PASSED
		if f.t.Failed() && !wasFailed {
			status = testboardv1.Status_STATUS_FAILED
			if s.failure == "" {
				s.failure = "步驟失敗（見 go test 輸出）"
			}
			if f.failure == "" {
				f.failure = fmt.Sprintf("步驟 %d「%s」：%s", f.seq, name, s.failure)
			}
		}
		f.reportStep(f.seq, name, s.spanID, status, start, s.failure)
	}()
	fn(s)
}

func (f *F) reportStep(seq int32, name string, spanID [8]byte, status testboardv1.Status, start time.Time, failure string) {
	if f.board == nil {
		return
	}
	_, err := f.board.ReportStep(context.Background(), &testboardv1.ReportStepRequest{
		FeatureResultId: f.frID, Seq: seq, Name: name, SpanId: spanID[:], Status: status,
		StartTime: timestamppb.New(start), Duration: durationpb.New(time.Since(start)), Failure: failure,
	})
	if err != nil {
		f.t.Logf("testboard ReportStep: %v", err)
	}
}

type stepKey struct{}

// S 是執行中的步驟。
type S struct {
	f       *F
	name    string
	spanID  [8]byte
	ctx     context.Context
	failure string
}

// Ctx 是這個步驟的 context：經 gateway 的呼叫以它帶上指向這個步驟的 traceparent。
func (s *S) Ctx() context.Context { return s.ctx }

// T 是這個功能的 *testing.T。
func (s *S) T() *testing.T { return s.f.t }

// Logf 寫入測試日誌。
func (s *S) Logf(format string, args ...any) {
	s.f.t.Helper()
	s.f.t.Logf(format, args...)
}

// Fatalf 讓這個步驟（與功能）失敗，原因會顯示在 testboard。
func (s *S) Fatalf(format string, args ...any) {
	s.f.t.Helper()
	msg := fmt.Sprintf(format, args...)
	if s.failure == "" {
		s.failure = msg
	}
	s.f.t.Fatal(msg)
}

// Must 在 err 不為 nil 時讓步驟失敗；what 說明在做什麼，例如「發文」。
func (s *S) Must(err error, what string) {
	s.f.t.Helper()
	if err != nil {
		s.Fatalf("%s：%v", what, err)
	}
}

// ExpectCode 確認 err 是指定的 Connect 錯誤碼（例如未驗證 email 時發文被拒）。
func (s *S) ExpectCode(err error, code connect.Code, what string) {
	s.f.t.Helper()
	if err == nil {
		s.Fatalf("%s：預期 %v，卻成功了", what, code)
	}
	if got := connect.CodeOf(err); got != code {
		s.Fatalf("%s：預期 %v，得到 %v（%v）", what, code, got, err)
	}
}

// Eventually 每隔一段時間呼叫 cond，直到它回傳 true；逾時則讓步驟失敗，原因為最後一次的說明。
// 用在最終一致的結果上，例如 fanout 後的首頁、通知。
func (s *S) Eventually(timeout time.Duration, what string, cond func() (ok bool, detail string)) {
	s.f.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, detail := cond()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			s.Fatalf("%s：%v 內沒有發生（%s）", what, timeout, detail)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// traceparent 回傳指向步驟的 W3C traceparent。
func (s *S) traceparent() string {
	return "00-" + hex.EncodeToString(s.f.traceID[:]) + "-" + hex.EncodeToString(s.spanID[:]) + "-01"
}
