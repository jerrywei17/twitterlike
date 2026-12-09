// Package authctx 在服務之間傳遞「已驗證的使用者身分」。
//
// gateway / mobile-bff 驗證 JWT 後，把使用者 ID 放進 UserIDHeader 往下傳；
// 內部服務不重新驗 JWT，只信任這個 header。因此 gateway 必須移除外部請求
// 自帶的同名 header，內部服務也不可直接對外暴露。
package authctx

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"connectrpc.com/connect"
)

// UserIDHeader 是服務間傳遞使用者 ID 的 metadata key。
const UserIDHeader = "X-Twitterlike-User-Id"

type ctxKey struct{}

// WithUserID 把使用者 ID 放進 context。
func WithUserID(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// UserID 取得 context 中的使用者 ID；未驗證時 ok 為 false。
func UserID(ctx context.Context) (id int64, ok bool) {
	id, ok = ctx.Value(ctxKey{}).(int64)
	return id, ok
}

// RequireUserID 取得使用者 ID，未驗證時回傳 connect.CodeUnauthenticated。
func RequireUserID(ctx context.Context) (int64, error) {
	if id, ok := UserID(ctx); ok {
		return id, nil
	}
	return 0, connect.NewError(connect.CodeUnauthenticated, errors.New("missing user identity"))
}

// Interceptor 從 request header 讀出使用者 ID 放進 context；
// 呼叫其他服務時（client 端）則把 context 中的 ID 寫進 header。
// header 不存在時視為匿名請求；格式錯誤則拒絕。
func Interceptor() connect.Interceptor { return interceptor{} }

type interceptor struct{}

func (interceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if req.Spec().IsClient {
			propagate(ctx, req.Header())
			return next(ctx, req)
		}
		ctx, err := extract(ctx, req.Header())
		if err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func (interceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		propagate(ctx, conn.RequestHeader())
		return conn
	}
}

func (interceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		ctx, err := extract(ctx, conn.RequestHeader())
		if err != nil {
			return err
		}
		return next(ctx, conn)
	}
}

func propagate(ctx context.Context, h http.Header) {
	if id, ok := UserID(ctx); ok {
		h.Set(UserIDHeader, strconv.FormatInt(id, 10))
	}
}

func extract(ctx context.Context, h http.Header) (context.Context, error) {
	v := h.Get(UserIDHeader)
	if v == "" {
		return ctx, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return ctx, connect.NewError(connect.CodeUnauthenticated, errors.New("malformed user identity"))
	}
	return WithUserID(ctx, id), nil
}
