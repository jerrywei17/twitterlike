package service

import (
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

func TestBuildTrace(t *testing.T) {
	t0 := time.UnixMicro(1_000)
	steps := []store.Step{{Seq: 1, Name: "發文", SpanID: []byte("step0001"), StartedAt: t0, DurationUs: 100, Status: StatusFailed}}
	spans := []store.Span{
		{SpanID: []byte("gw000001"), ParentSpanID: []byte("step0001"), Service: "gateway", Kind: 2, Name: "gw", StartUs: 1010, EndUs: 1090, Error: true, Attrs: []byte(`{}`)},
		{SpanID: []byte("tw000001"), ParentSpanID: []byte("gw000001"), Service: "tweet", Kind: 2, Name: "tw", StartUs: 1020, EndUs: 1080, Error: true, Attrs: []byte(`{}`)},
		{SpanID: []byte("db000001"), ParentSpanID: []byte("tw000001"), Service: "tweet", Kind: 3, Name: "INSERT", StartUs: 1030, EndUs: 1040, Attrs: []byte(`{"db.system":"postgresql"}`)},
		{SpanID: []byte("or000001"), ParentSpanID: []byte("missing1"), Service: "fanout", Kind: 5, Name: "late", StartUs: 2000, EndUs: 2001, Attrs: []byte(`{}`)},
	}

	rows, hidden, services := buildTrace(steps, spans, false, true)
	if hidden != 1 {
		t.Errorf("hidden = %d, want 1 (the db span)", hidden)
	}
	want := []struct {
		kind, name string
		depth      int
	}{{"step", "發文", 0}, {"server", "gw", 1}, {"server", "tw", 2}, {"group", "未對應到步驟的 span", 0}, {"consumer", "late", 1}}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
	for i, w := range want {
		if rows[i].Kind != w.kind || rows[i].Name != w.name || rows[i].Depth != w.depth {
			t.Errorf("row %d = %s %q depth %d, want %s %q depth %d", i, rows[i].Kind, rows[i].Name, rows[i].Depth, w.kind, w.name, w.depth)
		}
	}
	// 最可能的原因是最深的錯誤（tweet），不是把錯誤往上傳的 gateway。
	if rows[1].RootCause || !rows[2].RootCause {
		t.Errorf("root cause: gw=%v tw=%v, want tw", rows[1].RootCause, rows[2].RootCause)
	}
	if len(services) != 3 {
		t.Errorf("services = %v", services)
	}

	rows, hidden, _ = buildTrace(steps, spans, true, false)
	if hidden != 0 || len(rows) != 6 {
		t.Errorf("with storage: %d rows, %d hidden", len(rows), hidden)
	}
	for _, r := range rows {
		if r.RootCause {
			t.Errorf("passed feature should not mark a root cause: %+v", r)
		}
	}
}

func TestRootCauseOnlyInFailedSteps(t *testing.T) {
	rows := []TraceRow{
		{Kind: "step", Seq: 1},                              // 通過的步驟
		{Kind: "server", Depth: 1, Error: true, StartUs: 1}, // 輪詢時預期的錯誤
		{Kind: "step", Seq: 2, Error: true},                 // 失敗的步驟
		{Kind: "server", Depth: 1, Error: true, StartUs: 5}, // gateway
		{Kind: "client", Depth: 2, Error: true, StartUs: 6}, // 真正的原因
		{Kind: "server", Depth: 1, StartUs: 7},
	}
	markRootCause(rows)
	for i, r := range rows {
		if r.RootCause != (i == 4) {
			t.Errorf("row %d RootCause = %v", i, r.RootCause)
		}
	}
}
