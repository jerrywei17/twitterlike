// Package otlp 接收 OTLP/HTTP 的 trace（POST /v1/traces，protobuf 或 JSON），轉成 service.SpanIn。
//
// 本機的服務把 span 送到 testboard；只有屬於已登記功能的 span 會被保留。
// 設定 forward 時，原始請求另外轉送給另一個 OTLP 接收端（例如 Jaeger），兩邊都看得到。
package otlp

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
)

// Path 是 OTLP/HTTP 的 trace 路徑。
const Path = "/v1/traces"

const maxBody = 16 << 20

// Ingester 保留收到的 span，回傳保留的數量。
type Ingester func(ctx context.Context, spans []service.SpanIn) (int, error)

type Handler struct {
	ingest  Ingester
	forward string // 轉送的 OTLP endpoint（不含 /v1/traces）；空字串表示不轉送
	client  *http.Client
}

func New(ingest Ingester, forward string) *Handler {
	return &Handler{ingest: ingest, forward: strings.TrimRight(forward, "/"), client: &http.Client{Timeout: 5 * time.Second}}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if h.forward != "" {
		go h.forwardCopy(raw, r.Header.Get("Content-Type"), r.Header.Get("Content-Encoding"))
	}
	body := raw
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			http.Error(w, "gzip: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body, err = io.ReadAll(io.LimitReader(zr, maxBody)); err != nil {
			http.Error(w, "gzip: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	isJSON := false
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct == "application/json" {
		isJSON = true
	}
	var req coltracepb.ExportTraceServiceRequest
	if isJSON {
		err = protojson.Unmarshal(body, &req)
	} else {
		err = proto.Unmarshal(body, &req)
	}
	if err != nil {
		http.Error(w, "decode: "+err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := h.ingest(r.Context(), Convert(&req)); err != nil {
		slog.ErrorContext(r.Context(), "ingest spans", "err", err)
		http.Error(w, "ingest failed", http.StatusServiceUnavailable)
		return
	}
	resp := &coltracepb.ExportTraceServiceResponse{}
	var out []byte
	if isJSON {
		w.Header().Set("Content-Type", "application/json")
		out, _ = protojson.Marshal(resp)
	} else {
		w.Header().Set("Content-Type", "application/x-protobuf")
		out, _ = proto.Marshal(resp)
	}
	_, _ = w.Write(out)
}

func (h *Handler) forwardCopy(body []byte, contentType, encoding string) {
	req, err := http.NewRequest(http.MethodPost, h.forward+Path, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", contentType)
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		slog.Debug("forward spans", "err", err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// Convert 把 OTLP 請求攤平成 span 清單。
func Convert(req *coltracepb.ExportTraceServiceRequest) []service.SpanIn {
	var out []service.SpanIn
	for _, rs := range req.GetResourceSpans() {
		var svc, version string
		for _, kv := range rs.GetResource().GetAttributes() {
			switch kv.GetKey() {
			case "service.name":
				svc = kv.GetValue().GetStringValue()
			case "service.version":
				version = kv.GetValue().GetStringValue()
			}
		}
		for _, ss := range rs.GetScopeSpans() {
			for _, sp := range ss.GetSpans() {
				attrs := make(map[string]any, len(sp.GetAttributes()))
				for _, kv := range sp.GetAttributes() {
					attrs[kv.GetKey()] = value(kv.GetValue())
				}
				out = append(out, service.SpanIn{
					TraceID: sp.GetTraceId(), SpanID: sp.GetSpanId(), ParentSpanID: sp.GetParentSpanId(),
					Service: svc, Version: version, Kind: int16(sp.GetKind()), Name: sp.GetName(),
					StartUs: int64(sp.GetStartTimeUnixNano() / 1000), EndUs: int64(sp.GetEndTimeUnixNano() / 1000),
					Error:         sp.GetStatus().GetCode() == tracepb.Status_STATUS_CODE_ERROR,
					StatusMessage: sp.GetStatus().GetMessage(),
					Attrs:         attrs,
				})
			}
		}
	}
	return out
}

func value(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue
	case *commonpb.AnyValue_ArrayValue:
		vals := make([]any, 0, len(x.ArrayValue.GetValues()))
		for _, e := range x.ArrayValue.GetValues() {
			vals = append(vals, value(e))
		}
		return vals
	case nil:
		return nil
	default:
		return fmt.Sprint(x)
	}
}
