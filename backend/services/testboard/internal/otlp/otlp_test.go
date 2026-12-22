package otlp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
)

func str(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func sampleRequest() *coltracepb.ExportTraceServiceRequest {
	return &coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{str("service.name", "tweet"), str("service.version", "v1")}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{
			TraceId: bytes.Repeat([]byte{1}, 16), SpanId: bytes.Repeat([]byte{2}, 8), ParentSpanId: bytes.Repeat([]byte{3}, 8),
			Name: "CreateTweet", Kind: tracepb.Span_SPAN_KIND_SERVER,
			StartTimeUnixNano: 2_000_000, EndTimeUnixNano: 5_000_000,
			Attributes: []*commonpb.KeyValue{str("rpc.method", "CreateTweet"),
				{Key: "n", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 7}}}},
			Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "boom"},
		}}}},
	}}}
}

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		name        string
		contentType string
		marshal     func(proto.Message) ([]byte, error)
	}{
		{"protobuf", "application/x-protobuf", proto.Marshal},
		{"json", "application/json", protojson.Marshal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []service.SpanIn
			h := New(func(_ context.Context, s []service.SpanIn) (int, error) { got = s; return len(s), nil }, "")
			body, _ := tc.marshal(sampleRequest())
			req := httptest.NewRequest(http.MethodPost, Path, bytes.NewReader(body))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if len(got) != 1 {
				t.Fatalf("got %d spans", len(got))
			}
			s := got[0]
			if s.Service != "tweet" || s.Version != "v1" || s.Kind != 2 || s.StartUs != 2000 || s.EndUs != 5000 ||
				!s.Error || s.StatusMessage != "boom" || s.Attrs["rpc.method"] != "CreateTweet" || s.Attrs["n"] != int64(7) {
				t.Errorf("span = %+v", s)
			}
		})
	}
}

func TestForward(t *testing.T) {
	received := make(chan []byte, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		if r.URL.Path == Path {
			received <- buf.Bytes()
		}
	}))
	defer upstream.Close()
	h := New(func(context.Context, []service.SpanIn) (int, error) { return 0, nil }, upstream.URL+"/")
	body, _ := proto.Marshal(sampleRequest())
	req := httptest.NewRequest(http.MethodPost, Path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/x-protobuf")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got := <-received; !bytes.Equal(got, body) {
		t.Error("forwarded body differs")
	}
}
