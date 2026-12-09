package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/password"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/store"
)

// ErrReauthFailed：刪除帳號前的身分確認失敗（密碼錯誤、Google 帳號不符等）。
var ErrReauthFailed = errors.New("re-authentication failed")

// DeleteAccount 確認身分後永久刪除帳號，並發出 UserDeleted（USER_REQUESTED）。
// 有密碼的帳號可用密碼或已綁定的 Google 帳號確認；沒有密碼的帳號只能用 Google。
func (s *Service) DeleteAccount(ctx context.Context, userID int64, pw, googleIDToken, googleNonce string) error {
	if err := s.reauthenticate(ctx, userID, pw, googleIDToken, googleNonce); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := store.New(tx).GetCredentialByUserIDForUpdate(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return ErrReauthFailed // 同時刪除兩次：第二次找不到帳號
		} else if err != nil {
			return fmt.Errorf("lock credential: %w", err)
		}
		return s.deleteUsers(ctx, tx, []int64{userID}, eventsv1.UserDeletedReason_USER_DELETED_REASON_USER_REQUESTED)
	})
}

func (s *Service) reauthenticate(ctx context.Context, userID int64, pw, googleIDToken, googleNonce string) error {
	q := store.New(s.pool)
	cred, err := q.GetCredentialByUserID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = password.Verify(pw, s.dummyHash)
		return ErrReauthFailed
	}
	if err != nil {
		return fmt.Errorf("get credential: %w", err)
	}
	switch {
	case pw != "":
		if !cred.PasswordHash.Valid {
			_, _ = password.Verify(pw, s.dummyHash)
			return ErrReauthFailed
		}
		ok, err := password.Verify(pw, cred.PasswordHash.String)
		if err != nil {
			return fmt.Errorf("verify password: %w", err)
		}
		if !ok {
			return ErrReauthFailed
		}
		return nil
	case googleIDToken != "":
		claims, err := s.verifyGoogle(ctx, googleIDToken, googleNonce)
		if errors.Is(err, ErrProviderNotConfigured) {
			return err
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrReauthFailed, err)
		}
		ident, err := q.GetIdentity(ctx, store.GetIdentityParams{Provider: ProviderGoogle, Subject: claims.Subject})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && ident.UserID != userID) {
			return fmt.Errorf("%w: google account is not linked to this account", ErrReauthFailed)
		}
		return err
	default:
		return fmt.Errorf("%w: password or google_id_token is required", ErrReauthFailed)
	}
}
