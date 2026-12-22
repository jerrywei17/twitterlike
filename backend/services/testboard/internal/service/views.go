package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

// Overview 是總覽頁：每個功能在最近幾次執行的結果。
type Overview struct {
	Env     int16
	Runs    []store.ListRunsRow // 舊到新
	Domains []DomainRows
}

type DomainRows struct {
	Domain   string
	Features []FeatureRow
}

type FeatureRow struct {
	TestName string
	Title    string
	Cells    []Cell   // 與 Overview.Runs 對齊
	Services []string // 最近一次結果經過的服務
}

// Cell 是一個功能在一次執行中的結果；ResultID 為 0 表示那次沒有執行這個功能。
type Cell struct {
	ResultID   int64
	Status     int16
	DurationUs int64
	Failure    string
}

// Overview 回傳環境 env 最近 n 次執行的總覽。
func (s *Service) Overview(ctx context.Context, env int16, n int32) (Overview, error) {
	ov := Overview{Env: env}
	runs, err := s.q.ListRuns(ctx, store.ListRunsParams{Env: env, MaxRows: n})
	if err != nil {
		return ov, err
	}
	slices.Reverse(runs)
	ov.Runs = runs
	if len(runs) == 0 {
		return ov, nil
	}
	col := make(map[int64]int, len(runs))
	runIDs := make([]int64, len(runs))
	for i, r := range runs {
		col[r.ID] = i
		runIDs[i] = r.ID
	}
	results, err := s.q.ResultsForRuns(ctx, runIDs)
	if err != nil {
		return ov, err
	}
	type feat struct {
		row    FeatureRow
		domain string
		latest int64 // 最近一次結果的 ID
		latCol int
	}
	byID := map[int64]*feat{}
	for _, r := range results {
		f := byID[r.FeatureID]
		if f == nil {
			f = &feat{row: FeatureRow{TestName: r.TestName, Title: r.Title, Cells: make([]Cell, len(runs))}, domain: r.Domain, latCol: -1}
			byID[r.FeatureID] = f
		}
		c := col[r.RunID]
		f.row.Cells[c] = Cell{ResultID: r.ID, Status: r.Status, DurationUs: r.DurationUs, Failure: r.Failure}
		if c >= f.latCol {
			f.latCol, f.latest = c, r.ID
		}
	}
	latest := make([]int64, 0, len(byID))
	for _, f := range byID {
		latest = append(latest, f.latest)
	}
	svcs, err := s.q.ServicesForResults(ctx, latest)
	if err != nil {
		return ov, err
	}
	svcByResult := map[int64][]string{}
	for _, r := range svcs {
		svcByResult[r.FeatureResultID] = append(svcByResult[r.FeatureResultID], r.Service)
	}
	domains := map[string]*DomainRows{}
	for _, f := range byID {
		f.row.Services = svcByResult[f.latest]
		d := domains[f.domain]
		if d == nil {
			d = &DomainRows{Domain: f.domain}
			domains[f.domain] = d
		}
		d.Features = append(d.Features, f.row)
	}
	for _, d := range domains {
		slices.SortFunc(d.Features, func(a, b FeatureRow) int { return cmp.Compare(a.TestName, b.TestName) })
		ov.Domains = append(ov.Domains, *d)
	}
	slices.SortFunc(ov.Domains, func(a, b DomainRows) int { return cmp.Compare(a.Domain, b.Domain) })
	return ov, nil
}

// TraceView 是一個功能結果的 trace：步驟與其下的 span，依顯示順序攤平。
type TraceView struct {
	Result   store.GetFeatureResultRow
	Run      store.Run
	Rows     []TraceRow
	StartUs  int64 // 時間軸範圍（Unix 微秒）
	EndUs    int64
	Hidden   int      // 未顯示的資料庫／快取 span 數
	Services []string // 經過的服務
	Spans    int
}

type TraceRow struct {
	Depth     int
	Kind      string // step、server、client、producer、consumer、internal、group
	Service   string
	Name      string
	StartUs   int64
	EndUs     int64
	Error     bool
	Message   string
	Attrs     []Attr
	Seq       int32 // 步驟序號（Kind 為 step 時）
	RootCause bool  // 功能失敗時，最可能的原因（最早開始、底下沒有其他錯誤的錯誤 span）
}

type Attr struct{ Key, Value string }

var kindNames = map[int16]string{1: "internal", 2: "server", 3: "client", 4: "producer", 5: "consumer"}

// Trace 回傳功能結果 id 的 trace。showStorage 為 false 時不顯示資料庫與快取的 span。
func (s *Service) Trace(ctx context.Context, id int64, showStorage bool) (TraceView, error) {
	var v TraceView
	fr, err := s.featureResult(ctx, id)
	if err != nil {
		return v, err
	}
	run, err := s.q.GetRun(ctx, fr.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	steps, err := s.q.ListSteps(ctx, id)
	if err != nil {
		return v, err
	}
	spans, err := s.q.ListSpans(ctx, id)
	if err != nil {
		return v, err
	}
	v.Result, v.Run, v.Spans = fr, run, len(spans)
	v.Rows, v.Hidden, v.Services = buildTrace(steps, spans, showStorage, fr.Status == StatusFailed)
	v.StartUs = fr.StartedAt.UnixMicro()
	v.EndUs = v.StartUs + fr.DurationUs
	for _, r := range v.Rows {
		if r.Kind == "group" {
			continue
		}
		v.StartUs = min(v.StartUs, r.StartUs)
		v.EndUs = max(v.EndUs, r.EndUs)
	}
	if v.EndUs <= v.StartUs {
		v.EndUs = v.StartUs + 1
	}
	return v, nil
}

func buildTrace(steps []store.Step, spans []store.Span, showStorage, failed bool) (rows []TraceRow, hidden int, services []string) {
	known := map[string]bool{}
	for _, st := range steps {
		known[string(st.SpanID)] = true
	}
	for _, sp := range spans {
		known[string(sp.SpanID)] = true
	}
	children := map[string][]store.Span{}
	var orphans []store.Span
	svcSet := map[string]bool{}
	for _, sp := range spans {
		svcSet[sp.Service] = true
		if p := string(sp.ParentSpanID); p != "" && known[p] {
			children[p] = append(children[p], sp)
		} else {
			orphans = append(orphans, sp)
		}
	}
	for svc := range svcSet {
		services = append(services, svc)
	}
	slices.Sort(services)

	var walk func(sp store.Span, depth int)
	walk = func(sp store.Span, depth int) {
		attrs := decodeAttrs(sp.Attrs)
		if !showStorage && isStorage(attrs) {
			hidden += 1 + countDescendants(children, sp.SpanID)
			return
		}
		rows = append(rows, TraceRow{
			Depth: depth, Kind: kindNames[sp.Kind], Service: sp.Service, Name: sp.Name,
			StartUs: sp.StartUs, EndUs: sp.EndUs, Error: sp.Error, Message: sp.StatusMessage, Attrs: attrs,
		})
		kids := children[string(sp.SpanID)]
		slices.SortStableFunc(kids, func(a, b store.Span) int { return cmp.Compare(a.StartUs, b.StartUs) })
		for _, k := range kids {
			walk(k, depth+1)
		}
	}
	for _, st := range steps {
		start := st.StartedAt.UnixMicro()
		rows = append(rows, TraceRow{
			Kind: "step", Name: st.Name, StartUs: start, EndUs: start + st.DurationUs,
			Error: st.Status == StatusFailed, Message: st.Failure, Seq: st.Seq,
		})
		kids := children[string(st.SpanID)]
		slices.SortStableFunc(kids, func(a, b store.Span) int { return cmp.Compare(a.StartUs, b.StartUs) })
		for _, k := range kids {
			walk(k, 1)
		}
	}
	if len(orphans) > 0 {
		rows = append(rows, TraceRow{Kind: "group", Name: "未對應到步驟的 span"})
		for _, sp := range orphans {
			walk(sp, 1)
		}
	}
	if failed {
		markRootCause(rows)
	}
	return rows, hidden, services
}

// markRootCause 在失敗的步驟中，標出最早開始、底下沒有其他錯誤的錯誤 span。
// 通過的步驟中的錯誤不算（例如 Eventually 輪詢時預期會出現的 NOT_FOUND）；
// 失敗的步驟中沒有錯誤 span 時（例如斷言失敗），不標示。
func markRootCause(rows []TraceRow) {
	best := -1
	inFailedStep := false
	for i, r := range rows {
		switch r.Kind {
		case "step":
			inFailedStep = r.Error
			continue
		case "group":
			inFailedStep = false
			continue
		}
		if !r.Error || !inFailedStep {
			continue
		}
		leaf := true
		for j := i + 1; j < len(rows) && rows[j].Depth > r.Depth; j++ {
			if rows[j].Error {
				leaf = false
				break
			}
		}
		if leaf && (best < 0 || r.StartUs < rows[best].StartUs) {
			best = i
		}
	}
	if best >= 0 {
		rows[best].RootCause = true
	}
}

func countDescendants(children map[string][]store.Span, id []byte) int {
	n := 0
	for _, k := range children[string(id)] {
		n += 1 + countDescendants(children, k.SpanID)
	}
	return n
}

func isStorage(attrs []Attr) bool {
	for _, a := range attrs {
		if a.Key == "db.system" || a.Key == "db.system.name" {
			return true
		}
	}
	return false
}

func decodeAttrs(raw []byte) []Attr {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	out := make([]Attr, 0, len(m))
	for k, v := range m {
		out = append(out, Attr{Key: k, Value: fmt.Sprint(v)})
	}
	slices.SortFunc(out, func(a, b Attr) int { return cmp.Compare(a.Key, b.Key) })
	return out
}
