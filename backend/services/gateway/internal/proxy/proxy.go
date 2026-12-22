// Package proxy 是 gateway 的核心：檢查 RPC 是否開放、驗證身分、限流，再反向代理到內部服務。
// 錯誤以呼叫端使用的協定（Connect / gRPC / gRPC-Web）回傳。
package proxy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jerrywei17/twitterlike/backend/libs/rpcclient"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/jwtauth"
	"github.com/jerrywei17/twitterlike/backend/services/gateway/internal/policy"
)

var tracer = otel.Tracer("github.com/jerrywei17/twitterlike/backend/services/gateway/internal/proxy")

const (
	requestIDHeader = "X-Request-Id"
	internalPrefix  = "X-Twitterlike-" // 內部專用 header，外部請求帶進來一律移除
)

type Verifier interface {
	Verify(ctx context.Context, token string) (jwtauth.Claims, error)
}

// ErrorReasonEmailNotVerified 放在 PERMISSION_DENIED 錯誤的 ErrorInfo.reason，
// 客戶端據此引導使用者驗證 email。
const ErrorReasonEmailNotVerified = "EMAIL_NOT_VERIFIED"

// ErrorReasonAccountSuspended 放在 UNAUTHENTICATED 錯誤的 ErrorInfo.reason：
// 停權前簽發、尚未過期的 access token。客戶端會嘗試 refresh，而 refresh token 已在停權時撤銷。
const ErrorReasonAccountSuspended = "ACCOUNT_SUSPENDED"

// Suspensions 回報使用者是否停權中。
type Suspensions interface {
	IsSuspended(ctx context.Context, userID int64) (bool, error)
}

type Limiter interface {
	Allow(ctx context.Context, class policy.RateClass, key string) (allowed bool, retryAfter time.Duration, err error)
}

type Config struct {
	Routes    map[string]policy.Route
	Upstreams map[string]*url.URL // 上游名稱 → base URL
	Verifier  Verifier
	Limiter   Limiter // nil 表示不限流
	// Suspensions 為 nil 表示不檢查停權（只靠 access token 過期）。
	Suspensions Suspensions
	// 前面有幾層可信任的反向代理（LB / ingress）會附加 X-Forwarded-For；0 表示直接用連線來源 IP。
	TrustedProxyHops int
	MaxRequestBytes  int64
	RequestTimeout   time.Duration
	// Streams 中的 RPC（長時間的 server streaming）改用 StreamTimeout；0 表示不限。
	Streams       map[string]bool
	StreamTimeout time.Duration
	// Transport 預設為 h2c（明文 HTTP/2），內部服務都支援；gRPC 需要 HTTP/2 才能傳 trailer。
	Transport http.RoundTripper
	// TrustIncomingTrace 為 true 時沿用請求帶來的 traceparent（例如 web 的 Next.js server、API 回歸測試）；
	// false 時捨棄外部的 trace header，由 gateway 開始新的 trace。
	TrustIncomingTrace bool
}

type Handler struct {
	cfg     Config
	proxies map[string]*httputil.ReverseProxy
	errw    *connect.ErrorWriter
}

func New(cfg Config) (*Handler, error) {
	if cfg.Transport == nil {
		cfg.Transport = H2CTransport()
	}
	h := &Handler{cfg: cfg, proxies: map[string]*httputil.ReverseProxy{}, errw: connect.NewErrorWriter()}
	for name, target := range cfg.Upstreams {
		h.proxies[name] = h.newReverseProxy(target)
	}
	for proc, r := range cfg.Routes {
		if _, ok := h.proxies[r.Upstream]; !ok {
			return nil, fmt.Errorf("proxy: route %s uses unknown upstream %q", proc, r.Upstream)
		}
	}
	return h, nil
}

// H2CTransport 以明文 HTTP/2 連線內部服務。
func H2CTransport() *http.Transport { return rpcclient.H2CTransport() }

func (h *Handler) newReverseProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.Out.Header["X-Forwarded-For"] = pr.In.Header["X-Forwarded-For"]
			pr.SetXForwarded()
		},
		Transport:     h.cfg.Transport,
		FlushInterval: -1, // 立即 flush，支援 streaming
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			code := connect.CodeUnavailable
			var maxErr *http.MaxBytesError
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				code = connect.CodeDeadlineExceeded
			case errors.Is(err, context.Canceled):
				code = connect.CodeCanceled
			case errors.As(err, &maxErr):
				code = connect.CodeResourceExhausted
			}
			slog.WarnContext(r.Context(), "upstream error", "path", r.URL.Path, "err", err)
			h.writeError(w, r, connect.NewError(code, errors.New(strings.ToLower(code.String()))))
		},
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w}
	w = sw

	reqID := r.Header.Get(requestIDHeader)
	if !validRequestID(reqID) {
		reqID = newRequestID()
	}
	r.Header.Set(requestIDHeader, reqID)
	w.Header().Set(requestIDHeader, reqID)

	r, span := h.startSpan(r, reqID)
	defer span.End()

	var userID int64
	defer func() {
		if userID != 0 {
			span.SetAttributes(attribute.Int64("twitterlike.user_id", userID))
		}
		span.SetAttributes(attribute.Int("http.response.status_code", sw.status()))
		if sw.status() >= 400 {
			span.SetStatus(codes.Error, http.StatusText(sw.status()))
		}
		attrs := []any{
			"request_id", reqID,
			"procedure", r.URL.Path,
			"status", sw.status(),
			"duration_ms", time.Since(start).Milliseconds(),
		}
		if userID != 0 {
			attrs = append(attrs, "user_id", userID)
		}
		slog.InfoContext(r.Context(), "request", attrs...)
	}()

	// 1. 移除外部偽造的內部 header（含身分）。
	for k := range r.Header {
		if strings.HasPrefix(http.CanonicalHeaderKey(k), internalPrefix) {
			r.Header.Del(k)
		}
	}

	// 2. 只轉發明確開放的 RPC。
	route, ok := h.cfg.Routes[r.URL.Path]
	if !ok {
		h.writeError(w, r, connect.NewError(connect.CodeNotFound, errors.New("unknown procedure")))
		return
	}

	// 3. 身分。
	token, hasToken := bearerToken(r)
	r.Header.Del("Authorization") // 內部服務不需要 JWT
	if route.Access != policy.Public {
		if hasToken {
			claims, err := h.cfg.Verifier.Verify(r.Context(), token)
			if err != nil {
				h.writeError(w, r, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid access token")))
				return
			}
			if h.suspended(r.Context(), claims.UserID) {
				h.writeError(w, r, accountSuspendedError())
				return
			}
			if route.Access >= policy.Verified && !claims.EmailVerified {
				h.writeError(w, r, emailNotVerifiedError())
				return
			}
			if route.Access == policy.Admin && !claims.Admin {
				h.writeError(w, r, connect.NewError(connect.CodePermissionDenied, errors.New("administrators only")))
				return
			}
			userID = claims.UserID
			r.Header.Set(authctx.UserIDHeader, strconv.FormatInt(userID, 10))
		} else if route.Access >= policy.Required {
			h.writeError(w, r, connect.NewError(connect.CodeUnauthenticated, errors.New("missing access token")))
			return
		}
	}

	// 4. 限流：auth 類一律以 IP 計；其餘已登入以使用者計，匿名以 IP 計。
	if h.cfg.Limiter != nil {
		key := "ip:" + h.clientIP(r)
		if userID != 0 && route.Rate != policy.RateAuth {
			key = "u:" + strconv.FormatInt(userID, 10)
		}
		allowed, retryAfter, err := h.cfg.Limiter.Allow(r.Context(), route.Rate, key)
		switch {
		case err != nil:
			// Redis 故障時放行（可用性優先），只記錄。
			slog.WarnContext(r.Context(), "rate limiter unavailable; allowing request", "err", err)
		case !allowed:
			cerr := connect.NewError(connect.CodeResourceExhausted, errors.New("rate limit exceeded"))
			cerr.Meta().Set("Retry-After", strconv.Itoa(max(1, int(retryAfter.Round(time.Second).Seconds()))))
			h.writeError(w, r, cerr)
			return
		}
	}

	// 5. 請求大小與逾時。
	if h.cfg.MaxRequestBytes > 0 {
		if r.ContentLength > h.cfg.MaxRequestBytes {
			h.writeError(w, r, connect.NewError(connect.CodeResourceExhausted, errors.New("request too large")))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, h.cfg.MaxRequestBytes)
	}
	timeout := h.cfg.RequestTimeout
	if h.cfg.Streams[r.URL.Path] {
		timeout = h.cfg.StreamTimeout
	}
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		r = r.WithContext(ctx)
	}

	h.proxies[route.Upstream].ServeHTTP(w, r)
}

// suspended 查詢停權名單；Redis 故障時放行（可用性優先，最多 access token 效期內仍可使用），只記錄。
func (h *Handler) suspended(ctx context.Context, userID int64) bool {
	if h.cfg.Suspensions == nil {
		return false
	}
	ok, err := h.cfg.Suspensions.IsSuspended(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "suspension check unavailable; allowing request", "err", err)
		return false
	}
	return ok
}

func accountSuspendedError() *connect.Error {
	cerr := connect.NewError(connect.CodeUnauthenticated, errors.New("account is suspended"))
	if d, err := connect.NewErrorDetail(&errdetails.ErrorInfo{
		Reason: ErrorReasonAccountSuspended,
		Domain: "twitterlike",
	}); err == nil {
		cerr.AddDetail(d)
	}
	return cerr
}

func emailNotVerifiedError() *connect.Error {
	cerr := connect.NewError(connect.CodePermissionDenied, errors.New("email verification required"))
	if d, err := connect.NewErrorDetail(&errdetails.ErrorInfo{
		Reason: ErrorReasonEmailNotVerified,
		Domain: "twitterlike",
	}); err == nil {
		cerr.AddDetail(d)
	}
	return cerr
}

// startSpan 開始這個請求的 server span，並把它的 trace context 放進轉發給內部服務的 header。
func (h *Handler) startSpan(r *http.Request, reqID string) (*http.Request, trace.Span) {
	prop := otel.GetTextMapPropagator()
	ctx := r.Context()
	if h.cfg.TrustIncomingTrace {
		ctx = prop.Extract(ctx, propagation.HeaderCarrier(r.Header))
	}
	for _, k := range prop.Fields() {
		r.Header.Del(k)
	}
	procedure := strings.TrimPrefix(r.URL.Path, "/")
	service, method, _ := strings.Cut(procedure, "/")
	ctx, span := tracer.Start(ctx, "gateway "+procedure,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			attribute.String("rpc.service", service),
			attribute.String("rpc.method", method),
			attribute.String("twitterlike.request_id", reqID),
		))
	prop.Inject(ctx, propagation.HeaderCarrier(r.Header))
	return r.WithContext(ctx), span
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err *connect.Error) {
	span := trace.SpanFromContext(r.Context())
	span.SetAttributes(attribute.String("rpc.connect_rpc.error_code", err.Code().String()))
	span.SetStatus(codes.Error, err.Message())
	if werr := h.errw.Write(w, r, err); werr != nil {
		slog.DebugContext(r.Context(), "write error response", "err", werr)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	v := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(v, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(tok) == "" {
		return "", false
	}
	return strings.TrimSpace(tok), true
}

// clientIP 取得真實來源 IP。只信任最外層 TrustedProxyHops 個代理附加的 X-Forwarded-For 項目，
// 客戶端自己塞的值在最左邊，不會被採用。
func (h *Handler) clientIP(r *http.Request) string {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remote = r.RemoteAddr
	}
	if h.cfg.TrustedProxyHops <= 0 {
		return remote
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				hops = append(hops, p)
			}
		}
	}
	i := len(hops) - h.cfg.TrustedProxyHops
	if i < 0 || i >= len(hops) {
		return remote
	}
	if ip := net.ParseIP(hops[i]); ip != nil {
		return ip.String()
	}
	return remote
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !isRequestIDChar(c) {
			return false
		}
	}
	return true
}

func isRequestIDChar(c rune) bool {
	return c == '-' || c == '_' || c == '.' || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

func newRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// statusWriter 記錄 HTTP 狀態碼；實作 Unwrap 讓 ReverseProxy 仍可 Flush 與寫 trailer。
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusWriter) status() int {
	if s.code == 0 {
		return http.StatusOK
	}
	return s.code
}
