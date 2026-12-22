package proxy

import (
	"context"
	"net/http"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/oteltest"
)

func TestTraceTrustBoundary(t *testing.T) {
	const span = "gateway twitterlike.tweet.v1.TweetService/GetTweet"

	// 外部呼叫端（例如 API 回歸測試）的 span 與它送出的 traceparent。
	callerCtx, caller := oteltest.Start(t, "caller")
	caller.End()
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(callerCtx, carrier)
	callerTrace := caller.SpanContext().TraceID()

	upstreamTrace := func(h http.Header) trace.SpanContext {
		return trace.SpanContextFromContext(otel.GetTextMapPropagator().Extract(context.Background(), propagation.HeaderCarrier(h)))
	}

	t.Run("untrusted: starts a new trace", func(t *testing.T) {
		e := newEnv(t, nil)
		if _, err := e.client(withHeaders("traceparent", carrier["traceparent"])).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1}); err != nil {
			t.Fatal(err)
		}
		up := upstreamTrace(e.upstream.header())
		if !up.IsValid() || up.TraceID() == callerTrace {
			t.Fatalf("upstream trace = %s; want a new trace, not the caller's %s", up.TraceID(), callerTrace)
		}
		gw := oteltest.Find(t, up.TraceID(), span)
		if gw.Parent().IsValid() {
			t.Error("gateway span should be a root when incoming trace is untrusted")
		}
		if up.SpanID() != gw.SpanContext().SpanID() {
			t.Error("upstream should continue from the gateway span")
		}
	})

	t.Run("trusted: continues the caller's trace", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.TrustIncomingTrace = true })
		if _, err := e.client(withHeaders("traceparent", carrier["traceparent"])).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1}); err != nil {
			t.Fatal(err)
		}
		up := upstreamTrace(e.upstream.header())
		if up.TraceID() != callerTrace {
			t.Fatalf("upstream trace = %s, want caller's %s", up.TraceID(), callerTrace)
		}
		gw := oteltest.Find(t, callerTrace, span)
		if gw.Parent().SpanID() != caller.SpanContext().SpanID() {
			t.Errorf("gateway span parent = %s, want caller %s", gw.Parent().SpanID(), caller.SpanContext().SpanID())
		}
	})

	t.Run("records rejected calls", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.TrustIncomingTrace = true })
		// CreateTweet 需要登入；沒有 token 時 gateway 直接拒絕，不會轉發。
		_, err := e.client(withHeaders("traceparent", carrier["traceparent"])).CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "hi"})
		if err == nil {
			t.Fatal("expected unauthenticated")
		}
		gw := oteltest.Find(t, callerTrace, "gateway twitterlike.tweet.v1.TweetService/CreateTweet")
		if gw.Status().Code != codes.Error {
			t.Errorf("status = %v, want Error", gw.Status())
		}
	})
}
