package proxy

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"connectrpc.com/connect"

	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1/notificationv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/policy"
)

// fakeNotification 每 150ms 送出一次，內容為呼叫者的使用者 ID 加上序號。
type fakeNotification struct {
	notificationv1connect.UnimplementedNotificationServiceHandler
}

func (fakeNotification) WatchUnreadNotificationCount(ctx context.Context, _ *notificationv1.WatchUnreadNotificationCountRequest, s *connect.ServerStream[notificationv1.WatchUnreadNotificationCountResponse]) error {
	uid, err := authctx.RequireUserID(ctx)
	if err != nil {
		return err
	}
	for i := range int64(3) {
		if i > 0 {
			time.Sleep(150 * time.Millisecond)
		}
		if err := s.Send(&notificationv1.WatchUnreadNotificationCountResponse{Count: uid*10 + i}); err != nil {
			return err
		}
	}
	return nil
}

// 串流 RPC 不受一般請求逾時限制，逐則轉發（不緩衝），並帶上身分。
func TestStreamOutlivesRequestTimeout(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(notificationv1connect.NewNotificationServiceHandler(fakeNotification{}, connect.WithInterceptors(authctx.Interceptor())))
	up := h2cServer(t, mux)
	upURL, _ := url.Parse(up.URL)
	proc := notificationv1connect.NotificationServiceWatchUnreadNotificationCountProcedure

	newGateway := func(streams map[string]bool) string {
		h, err := New(Config{
			Routes:         map[string]policy.Route{proc: {Upstream: policy.UpstreamNotification, Access: policy.Required, Rate: policy.RateRead}},
			Upstreams:      map[string]*url.URL{policy.UpstreamNotification: upURL},
			Verifier:       fakeVerifier{},
			RequestTimeout: 100 * time.Millisecond,
			Streams:        streams,
			StreamTimeout:  5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		return h2cServer(t, h).URL
	}
	watch := func(base string) ([]int64, error) {
		c := notificationv1connect.NewNotificationServiceClient(http.DefaultClient, base, connect.WithInterceptors(bearer("good-42")))
		s, err := c.WatchUnreadNotificationCount(context.Background(), &notificationv1.WatchUnreadNotificationCountRequest{})
		if err != nil {
			return nil, err
		}
		defer func() { _ = s.Close() }()
		var got []int64
		start := time.Now()
		for s.Receive() {
			got = append(got, s.Msg().GetCount())
			if len(got) == 1 && time.Since(start) > 100*time.Millisecond {
				t.Errorf("first message delayed %v (buffered?)", time.Since(start))
			}
		}
		return got, s.Err()
	}

	got, err := watch(newGateway(policy.Streams()))
	if err != nil || len(got) != 3 || got[2] != 422 {
		t.Errorf("stream route: got %v, err %v", got, err)
	}
	// 對照：不在 Streams 中時被一般逾時切斷
	got, err = watch(newGateway(nil))
	if err == nil {
		t.Errorf("non-stream route not cut by request timeout: got %v", got)
	}
}

// bearer 為串流呼叫加上 Authorization（withHeaders 只處理 unary）。
type bearer string

func (b bearer) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc { return next }

func (b bearer) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		conn.RequestHeader().Set("Authorization", "Bearer "+string(b))
		return conn
	}
}

func (b bearer) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}
