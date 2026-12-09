// Package handler 把 Connect RPC 轉接到 service 層。
package handler

import (
	"context"
	"errors"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"log/slog"
	"net/http"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1/authv1connect"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/service"
)

type Handler struct {
	svc *service.Service
}

var _ authv1connect.AuthServiceHandler = (*Handler)(nil)

func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.RegisterResponse, error) {
	t, err := h.svc.Register(ctx, req.GetEmail(), req.GetPassword())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.RegisterResponse{UserId: t.UserID, Tokens: toProto(t)}, nil
}

func (h *Handler) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	t, err := h.svc.Login(ctx, req.GetEmail(), req.GetPassword())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.LoginResponse{UserId: t.UserID, Tokens: toProto(t)}, nil
}

func (h *Handler) RefreshToken(ctx context.Context, req *authv1.RefreshTokenRequest) (*authv1.RefreshTokenResponse, error) {
	t, err := h.svc.Refresh(ctx, req.GetRefreshToken())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.RefreshTokenResponse{UserId: t.UserID, Tokens: toProto(t)}, nil
}

func (h *Handler) Logout(ctx context.Context, req *authv1.LogoutRequest) (*authv1.LogoutResponse, error) {
	if err := h.svc.Logout(ctx, req.GetRefreshToken()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.LogoutResponse{}, nil
}

func (h *Handler) SignInWithGoogle(ctx context.Context, req *authv1.SignInWithGoogleRequest) (*authv1.SignInWithGoogleResponse, error) {
	t, newUser, err := h.svc.SignInWithGoogle(ctx, req.GetIdToken(), req.GetNonce())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.SignInWithGoogleResponse{UserId: t.UserID, Tokens: toProto(t), NewUser: newUser}, nil
}

func (h *Handler) LinkGoogle(ctx context.Context, req *authv1.LinkGoogleRequest) (*authv1.LinkGoogleResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	access, exp, err := h.svc.LinkGoogle(ctx, userID, req.GetIdToken(), req.GetNonce())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.LinkGoogleResponse{AccessToken: access, AccessTokenExpireTime: timestamppb.New(exp)}, nil
}

func (h *Handler) SendEmailVerification(ctx context.Context, _ *authv1.SendEmailVerificationRequest) (*authv1.SendEmailVerificationResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	exp, err := h.svc.SendEmailVerification(ctx, userID)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.SendEmailVerificationResponse{ExpireTime: timestamppb.New(exp)}, nil
}

func (h *Handler) VerifyEmail(ctx context.Context, req *authv1.VerifyEmailRequest) (*authv1.VerifyEmailResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	access, exp, err := h.svc.VerifyEmail(ctx, userID, req.GetCode())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.VerifyEmailResponse{AccessToken: access, AccessTokenExpireTime: timestamppb.New(exp)}, nil
}

func (h *Handler) RequestPasswordReset(ctx context.Context, req *authv1.RequestPasswordResetRequest) (*authv1.RequestPasswordResetResponse, error) {
	if err := h.svc.RequestPasswordReset(ctx, req.GetEmail()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.RequestPasswordResetResponse{}, nil
}

func (h *Handler) ResetPassword(ctx context.Context, req *authv1.ResetPasswordRequest) (*authv1.ResetPasswordResponse, error) {
	if err := h.svc.ResetPassword(ctx, req.GetToken(), req.GetNewPassword()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.ResetPasswordResponse{}, nil
}

func (h *Handler) GetAccount(ctx context.Context, _ *authv1.GetAccountRequest) (*authv1.GetAccountResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.svc.GetAccount(ctx, userID)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.GetAccountResponse{
		UserId:          a.UserID,
		Email:           a.Email,
		EmailVerified:   a.EmailVerified,
		HasPassword:     a.HasPassword,
		LinkedProviders: a.LinkedProviders,
		Admin:           a.Admin,
	}, nil
}

// SuspendAccount 與 UnsuspendAccount 是內部服務用（gateway 不開放）。
func (h *Handler) SuspendAccount(ctx context.Context, req *authv1.SuspendAccountRequest) (*authv1.SuspendAccountResponse, error) {
	if err := h.svc.Suspend(ctx, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.SuspendAccountResponse{}, nil
}

func (h *Handler) UnsuspendAccount(ctx context.Context, req *authv1.UnsuspendAccountRequest) (*authv1.UnsuspendAccountResponse, error) {
	if err := h.svc.Unsuspend(ctx, req.GetUserId()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.UnsuspendAccountResponse{}, nil
}

// JWKS 提供 GET /.well-known/jwks.json，給 gateway 取得驗章公鑰。
func JWKS(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(body)
	}
}

func toProto(t service.Tokens) *authv1.TokenPair {
	return &authv1.TokenPair{
		AccessToken:            t.AccessToken,
		AccessTokenExpireTime:  timestamppb.New(t.AccessExpiresAt),
		RefreshToken:           t.RefreshToken,
		RefreshTokenExpireTime: timestamppb.New(t.RefreshExpiresAt),
	}
}

func (h *Handler) DeleteAccount(ctx context.Context, req *authv1.DeleteAccountRequest) (*authv1.DeleteAccountResponse, error) {
	userID, err := authctx.RequireUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.DeleteAccount(ctx, userID, req.GetPassword(), req.GetGoogleIdToken(), req.GetGoogleNonce()); err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &authv1.DeleteAccountResponse{}, nil
}

func toConnectError(ctx context.Context, err error) error {
	var tooSoon *service.TooSoonError
	switch {
	case errors.As(err, &tooSoon):
		cerr := connect.NewError(connect.CodeResourceExhausted, err)
		cerr.Meta().Set("Retry-After", strconv.Itoa(max(1, int(tooSoon.RetryAfter.Seconds()+0.999))))
		return cerr
	case errors.Is(err, service.ErrAccountSuspended):
		cerr := connect.NewError(connect.CodePermissionDenied, err)
		if d, derr := connect.NewErrorDetail(&errdetails.ErrorInfo{Reason: "ACCOUNT_SUSPENDED", Domain: "twitterlike"}); derr == nil {
			cerr.AddDetail(d)
		}
		return cerr
	case errors.Is(err, service.ErrAccountNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, service.ErrReauthFailed):
		slog.InfoContext(ctx, "delete account re-authentication failed", "err", err)
		return connect.NewError(connect.CodePermissionDenied, service.ErrReauthFailed)
	case errors.Is(err, service.ErrInvalidCode), errors.Is(err, service.ErrInvalidResetToken):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrLinkRequiresVerifiedEmail):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrEmailAlreadyVerified), errors.Is(err, service.ErrNoPendingCode),
		errors.Is(err, service.ErrCodeExpired), errors.Is(err, service.ErrTooManyAttempts):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrMailUnavailable):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, service.ErrEmailTaken):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, service.ErrInvalidCredentials), errors.Is(err, service.ErrInvalidRefreshToken):
		return connect.NewError(connect.CodeUnauthenticated, err)
	case errors.Is(err, service.ErrInvalidIDToken):
		// 不回傳驗證失敗的細節。
		slog.InfoContext(ctx, "id token rejected", "err", err)
		return connect.NewError(connect.CodeUnauthenticated, service.ErrInvalidIDToken)
	case errors.Is(err, service.ErrAccountExistsUnverified), errors.Is(err, service.ErrIdentityConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, service.ErrProviderEmailNotVerified):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, service.ErrProviderNotConfigured):
		return connect.NewError(connect.CodeUnimplemented, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
