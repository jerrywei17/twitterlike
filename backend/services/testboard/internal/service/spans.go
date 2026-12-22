package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

// SpanIn 是從 OTLP 收到的一個 span。
type SpanIn struct {
	TraceID       []byte
	SpanID        []byte
	ParentSpanID  []byte // 沒有上層時為空
	Service       string
	Version       string
	Kind          int16 // OTLP SpanKind
	Name          string
	StartUs       int64
	EndUs         int64
	Error         bool
	StatusMessage string
	Attrs         map[string]any
}

// IngestSpans 保留屬於仍在接收中的功能（已登記的 trace）的 span，其他的丟棄。回傳保留的數量。
func (s *Service) IngestSpans(ctx context.Context, spans []SpanIn) (int, error) {
	var ids [][]byte
	for _, sp := range spans {
		if len(sp.TraceID) == 16 && !slices.ContainsFunc(ids, func(b []byte) bool { return string(b) == string(sp.TraceID) }) {
			ids = append(ids, sp.TraceID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	rows, err := s.q.AcceptingTraces(ctx, ids)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	owner := make(map[string]int64, len(rows))
	for _, r := range rows {
		owner[string(r.TraceID)] = r.ID
	}
	n := 0
	for _, sp := range spans {
		frID, ok := owner[string(sp.TraceID)]
		if !ok || len(sp.SpanID) != 8 {
			continue
		}
		attrs, err := json.Marshal(sp.Attrs)
		if err != nil {
			return n, fmt.Errorf("span attrs: %w", err)
		}
		parent := sp.ParentSpanID
		if len(parent) != 8 {
			parent = nil
		}
		if err := s.q.InsertSpan(ctx, store.InsertSpanParams{
			TraceID: sp.TraceID, SpanID: sp.SpanID, ParentSpanID: parent, FeatureResultID: frID,
			Service: sp.Service, Version: sp.Version, Kind: sp.Kind, Name: sp.Name,
			StartUs: sp.StartUs, EndUs: sp.EndUs, Error: sp.Error, StatusMessage: sp.StatusMessage, Attrs: attrs,
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
