package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/jwtauth"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/policy"
)

// fakeTweet 是上游 tweet 服務：回傳收到的身分，讓測試確認 gateway 轉發了什麼。
type fakeTweet struct {
	tweetv1connect.UnimplementedTweetServiceHandler
}

func (fakeTweet) CreateTweet(ctx context.Context, req *tweetv1.CreateTweetRequest) (*tweetv1.CreateTweetResponse, error) {
	id, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetText() == "boom" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("upstream says no"))
	}
	return &tweetv1.CreateTweetResponse{Tweet: &tweetv1.Tweet{AuthorId: id, Text: req.GetText()}}, nil
}

func (fakeTweet) GetTweet(ctx context.Context, req *tweetv1.GetTweetRequest) (*tweetv1.GetTweetResponse, error) {
	id, _ := authctx.UserID(ctx)
	return &tweetv1.GetTweetResponse{Tweet: &tweetv1.Tweet{Id: req.GetId(), AuthorId: id}}, nil
}

func (fakeTweet) BatchGetTweets(context.Context, *tweetv1.BatchGetTweetsRequest) (*tweetv1.BatchGetTweetsResponse, error) {
	return &tweetv1.BatchGetTweetsResponse{}, nil
}

type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, tok string) (jwtauth.Claims, error) {
	switch tok {
	case "good-42":
		return jwtauth.Claims{UserID: 42, EmailVerified: true}, nil
	case "unverified-7":
		return jwtauth.Claims{UserID: 7}, nil
	case "admin-1":
		return jwtauth.Claims{UserID: 1, EmailVerified: true, Admin: true}, nil
	}
	return jwtauth.Claims{}, errors.New("bad token")
}

type fakeSuspensions struct {
	ids map[int64]bool
	err error
}

func (f fakeSuspensions) IsSuspended(_ context.Context, id int64) (bool, error) {
	return f.ids[id], f.err
}

type fakeLimiter struct {
	mu    sync.Mutex
	deny  bool
	err   error
	calls []string
}

func (f *fakeLimiter) Allow(_ context.Context, class policy.RateClass, key string) (bool, time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, string(class)+"|"+key)
	return !f.deny, 3 * time.Second, f.err
}

func (f *fakeLimiter) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

// h2cServer 啟動支援明文 HTTP/2 的測試伺服器。
func h2cServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	var p http.Protocols
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)
	srv.Config.Protocols = &p
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

type env struct {
	gateway  *httptest.Server
	limiter  *fakeLimiter
	upstream *headerRecorder
}

type headerRecorder struct {
	mu   sync.Mutex
	last http.Header
	next http.Handler
}

func (h *headerRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.last = r.Header.Clone()
	h.mu.Unlock()
	h.next.ServeHTTP(w, r)
}

func (h *headerRecorder) header() http.Header {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.last
}

func newEnv(t *testing.T, mutate func(*Config)) *env {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(tweetv1connect.NewTweetServiceHandler(fakeTweet{}, connect.WithInterceptors(authctx.Interceptor())))
	rec := &headerRecorder{next: mux}
	up := h2cServer(t, rec)
	upURL, _ := url.Parse(up.URL)

	lim := &fakeLimiter{}
	cfg := Config{
		Routes: map[string]policy.Route{
			tweetv1connect.TweetServiceCreateTweetProcedure: {Upstream: policy.UpstreamTweet, Access: policy.Verified, Rate: policy.RateWrite},
			tweetv1connect.TweetServiceGetTweetProcedure:    {Upstream: policy.UpstreamTweet, Access: policy.Optional, Rate: policy.RateRead},
		},
		Upstreams:       map[string]*url.URL{policy.UpstreamTweet: upURL},
		Verifier:        fakeVerifier{},
		Limiter:         lim,
		MaxRequestBytes: 1 << 10,
		RequestTimeout:  5 * time.Second,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	h, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &env{gateway: h2cServer(t, h), limiter: lim, upstream: rec}
}

func (e *env) client(opts ...connect.ClientOption) tweetv1connect.TweetServiceClient {
	return tweetv1connect.NewTweetServiceClient(http.DefaultClient, e.gateway.URL, opts...)
}

// grpcClient 以 gRPC 協定（需 HTTP/2）呼叫 gateway。
func (e *env) grpcClient() tweetv1connect.TweetServiceClient {
	return tweetv1connect.NewTweetServiceClient(&http.Client{Transport: H2CTransport()}, e.gateway.URL, connect.WithGRPC())
}

func withHeaders(kv ...string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			for i := 0; i < len(kv); i += 2 {
				req.Header().Set(kv[i], kv[i+1])
			}
			return next(ctx, req)
		}
	}))
}

func TestAuthenticatedCallForwardsIdentity(t *testing.T) {
	e := newEnv(t, nil)
	for name, c := range map[string]tweetv1connect.TweetServiceClient{
		"connect": e.client(withHeaders("Authorization", "Bearer good-42")),
		"grpc":    tweetv1connect.NewTweetServiceClient(&http.Client{Transport: H2CTransport()}, e.gateway.URL, connect.WithGRPC(), withHeaders("Authorization", "Bearer good-42")),
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := c.CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "hi"})
			if err != nil {
				t.Fatal(err)
			}
			if resp.GetTweet().GetAuthorId() != 42 {
				t.Fatalf("author = %d, want 42", resp.GetTweet().GetAuthorId())
			}
			if h := e.upstream.header(); h.Get("Authorization") != "" {
				t.Error("Authorization forwarded to internal service")
			}
			if got := e.limiter.last(); got != "write|u:42" {
				t.Errorf("limiter key = %q, want write|u:42", got)
			}
		})
	}
}

func TestUpstreamErrorPassesThroughGRPC(t *testing.T) {
	e := newEnv(t, nil)
	c := tweetv1connect.NewTweetServiceClient(&http.Client{Transport: H2CTransport()}, e.gateway.URL,
		connect.WithGRPC(), withHeaders("Authorization", "Bearer good-42"))
	_, err := c.CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "boom"})
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "upstream says no") {
		t.Fatalf("err = %v, want upstream InvalidArgument via grpc trailers", err)
	}
}

func TestSpoofedIdentityHeaderIsStripped(t *testing.T) {
	e := newEnv(t, nil)
	// 匿名 + 偽造 header：Optional 路由應以匿名身分轉發
	resp, err := e.client(withHeaders(authctx.UserIDHeader, "999", "X-Twitterlike-Anything", "x")).
		GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetTweet().GetAuthorId() != 0 {
		t.Fatalf("spoofed identity reached upstream: %d", resp.GetTweet().GetAuthorId())
	}
	if h := e.upstream.header(); h.Get("X-Twitterlike-Anything") != "" {
		t.Error("internal header not stripped")
	}
	if got := e.limiter.last(); !strings.HasPrefix(got, "read|ip:") {
		t.Errorf("anonymous limiter key = %q, want ip-based", got)
	}

	// 偽造 header + 有效 token：以 token 為準
	resp, err = e.client(withHeaders(authctx.UserIDHeader, "999", "Authorization", "Bearer good-42")).
		GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if err != nil || resp.GetTweet().GetAuthorId() != 42 {
		t.Fatalf("got %v, %v; want author 42", resp, err)
	}
}

func TestAuthRequired(t *testing.T) {
	e := newEnv(t, nil)
	for name, opts := range map[string][]connect.ClientOption{
		"no token":     nil,
		"bad token":    {withHeaders("Authorization", "Bearer forged")},
		"wrong scheme": {withHeaders("Authorization", "Basic good-42")},
		"spoofed only": {withHeaders(authctx.UserIDHeader, "42")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.client(opts...).CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"})
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatalf("err = %v, want Unauthenticated", err)
			}
		})
	}
	// Optional 路由帶了無效 token 也要拒絕（讓客戶端知道該 refresh）
	_, err := e.client(withHeaders("Authorization", "Bearer forged")).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("optional+bad token err = %v", err)
	}
}

func TestSuspendedAccountRejected(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Suspensions = fakeSuspensions{ids: map[int64]bool{42: true}} })
	c := e.client(withHeaders("Authorization", "Bearer good-42"))
	_, err := c.CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"})
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeUnauthenticated {
		t.Fatalf("write err = %v, want Unauthenticated", err)
	}
	if reason := errorInfoReason(cerr); reason != ErrorReasonAccountSuspended {
		t.Errorf("reason = %q, want %q", reason, ErrorReasonAccountSuspended)
	}
	// 讀取也一樣：讓客戶端 refresh（會失敗）後以匿名身分繼續
	if _, err := c.GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("read err = %v, want Unauthenticated", err)
	}
	// 其他使用者不受影響
	if _, err := e.client(withHeaders("Authorization", "Bearer admin-1")).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1}); err != nil {
		t.Fatalf("other user err = %v", err)
	}
}

func TestSuspensionCheckFailureFailsOpen(t *testing.T) {
	e := newEnv(t, func(c *Config) {
		c.Suspensions = fakeSuspensions{ids: map[int64]bool{42: true}, err: errors.New("redis down")}
	})
	if _, err := e.client(withHeaders("Authorization", "Bearer good-42")).
		CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"}); err != nil {
		t.Fatalf("err = %v, want request allowed when suspension store is down", err)
	}
}

func TestUnlistedProcedureNotFound(t *testing.T) {
	e := newEnv(t, nil)
	_, err := e.client(withHeaders("Authorization", "Bearer good-42")).
		BatchGetTweets(context.Background(), &tweetv1.BatchGetTweetsRequest{Ids: []int64{1}})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("connect err = %v, want NotFound", err)
	}
	_, err = e.grpcClient().BatchGetTweets(context.Background(), &tweetv1.BatchGetTweetsRequest{})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("grpc err = %v, want NotFound", err)
	}
}

func TestRateLimited(t *testing.T) {
	e := newEnv(t, nil)
	e.limiter.deny = true
	_, err := e.client(withHeaders("Authorization", "Bearer good-42")).
		CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"})
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeResourceExhausted {
		t.Fatalf("err = %v, want ResourceExhausted", err)
	}
	if got := cerr.Meta().Get("Retry-After"); got != "3" {
		t.Errorf("Retry-After = %q, want 3", got)
	}
}

func TestLimiterFailureFailsOpen(t *testing.T) {
	e := newEnv(t, nil)
	e.limiter.err = errors.New("redis down")
	e.limiter.deny = true
	if _, err := e.client(withHeaders("Authorization", "Bearer good-42")).
		CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"}); err != nil {
		t.Fatalf("err = %v, want request allowed when limiter is down", err)
	}
}

func TestRequestTooLarge(t *testing.T) {
	e := newEnv(t, nil)
	_, err := e.client(withHeaders("Authorization", "Bearer good-42")).
		CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: strings.Repeat("a", 2000)})
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("err = %v, want ResourceExhausted", err)
	}
}

func TestUpstreamDown(t *testing.T) {
	dead, _ := url.Parse("http://127.0.0.1:1")
	e := newEnv(t, func(c *Config) { c.Upstreams[policy.UpstreamTweet] = dead })
	_, err := e.client().GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("err = %v, want Unavailable", err)
	}
}

func TestRequestID(t *testing.T) {
	e := newEnv(t, nil)
	req, _ := http.NewRequest(http.MethodPost, e.gateway.URL+tweetv1connect.TweetServiceGetTweetProcedure, strings.NewReader(`{"id":"1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(requestIDHeader, "abc-123")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.Header.Get(requestIDHeader) != "abc-123" || e.upstream.header().Get(requestIDHeader) != "abc-123" {
		t.Errorf("request id not propagated: resp=%q upstream=%q", resp.Header.Get(requestIDHeader), e.upstream.header().Get(requestIDHeader))
	}
	req.Header.Set(requestIDHeader, "bad id with spaces <script>")
	req.Body = http.NoBody
	resp, _ = http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	if got := resp.Header.Get(requestIDHeader); got == "" || strings.Contains(got, " ") {
		t.Errorf("invalid request id not replaced: %q", got)
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		hops   int
		remote string
		xff    []string
		want   string
	}{
		{0, "10.0.0.1:1234", []string{"6.6.6.6"}, "10.0.0.1"},            // 不信任 XFF
		{1, "10.0.0.1:1234", []string{"6.6.6.6, 1.2.3.4"}, "1.2.3.4"},    // 客戶端偽造的 6.6.6.6 被忽略
		{2, "10.0.0.1:1234", []string{"1.2.3.4", "10.0.0.9"}, "1.2.3.4"}, // 多個 header 合併
		{1, "10.0.0.1:1234", nil, "10.0.0.1"},                            // 沒有 XFF
		{3, "10.0.0.1:1234", []string{"1.2.3.4"}, "10.0.0.1"},            // 層數不足
		{1, "10.0.0.1:1234", []string{"not-an-ip"}, "10.0.0.1"},
	}
	for _, tt := range tests {
		h := &Handler{cfg: Config{TrustedProxyHops: tt.hops}}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = tt.remote
		for _, v := range tt.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := h.clientIP(r); got != tt.want {
			t.Errorf("hops=%d xff=%v: got %q, want %q", tt.hops, tt.xff, got, tt.want)
		}
	}
}

func TestUnverifiedEmailIsReadOnly(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client(withHeaders("Authorization", "Bearer unverified-7"))

	// 讀取可以，且帶著身分
	resp, err := c.GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if err != nil || resp.GetTweet().GetAuthorId() != 7 {
		t.Fatalf("read as unverified: %v, %v", resp, err)
	}

	// 寫入被拒，附 EMAIL_NOT_VERIFIED
	for name, cl := range map[string]tweetv1connect.TweetServiceClient{
		"connect": c,
		"grpc":    tweetv1connect.NewTweetServiceClient(&http.Client{Transport: H2CTransport()}, e.gateway.URL, connect.WithGRPC(), withHeaders("Authorization", "Bearer unverified-7")),
	} {
		_, err = cl.CreateTweet(context.Background(), &tweetv1.CreateTweetRequest{Text: "x"})
		var cerr *connect.Error
		if !errors.As(err, &cerr) || cerr.Code() != connect.CodePermissionDenied {
			t.Fatalf("%s: err = %v, want PermissionDenied", name, err)
		}
		found := false
		for _, d := range cerr.Details() {
			if v, err := d.Value(); err == nil {
				if info, ok := v.(*errdetails.ErrorInfo); ok && info.GetReason() == ErrorReasonEmailNotVerified {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s: missing ErrorInfo reason %s", name, ErrorReasonEmailNotVerified)
		}
	}
}

func TestAdminOnlyRoute(t *testing.T) {
	e := newEnv(t, func(c *Config) {
		// 把 GetTweet 當成管理者專用的路由
		c.Routes[tweetv1connect.TweetServiceGetTweetProcedure] = policy.Route{Upstream: policy.UpstreamTweet, Access: policy.Admin, Rate: policy.RateRead}
	})
	for tok, want := range map[string]connect.Code{"good-42": connect.CodePermissionDenied, "unverified-7": connect.CodePermissionDenied, "": connect.CodeUnauthenticated} {
		opts := []connect.ClientOption{}
		if tok != "" {
			opts = append(opts, withHeaders("Authorization", "Bearer "+tok))
		}
		_, err := e.client(opts...).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
		if connect.CodeOf(err) != want {
			t.Errorf("token %q: err = %v, want %v", tok, err, want)
		}
	}
	resp, err := e.client(withHeaders("Authorization", "Bearer admin-1")).GetTweet(context.Background(), &tweetv1.GetTweetRequest{Id: 1})
	if err != nil || resp.GetTweet().GetAuthorId() != 1 {
		t.Errorf("admin: %v, %v", resp, err)
	}
}

func errorInfoReason(cerr *connect.Error) string {
	for _, d := range cerr.Details() {
		if v, err := d.Value(); err == nil {
			if info, ok := v.(*errdetails.ErrorInfo); ok {
				return info.GetReason()
			}
		}
	}
	return ""
}
