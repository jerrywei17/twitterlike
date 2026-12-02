// Package service 是 auth 服務的業務邏輯：註冊、登入、refresh token 換發與撤銷。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/outbox"
	"github.com/twitterlike/backend/services/auth/internal/password"
	"github.com/twitterlike/backend/services/auth/internal/store"
	"github.com/twitterlike/backend/services/auth/internal/token"
)

const (
	MinPasswordLen = 8
	MaxPasswordLen = 128
	MaxEmailLen    = 254

	TopicAuthEvents = "auth.events.v1"
)

var (
	ErrInvalidArgument     = errors.New("invalid argument")
	ErrEmailTaken          = errors.New("email already registered")
	ErrInvalidCredentials  = errors.New("invalid email or password")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
)

type IDGenerator interface {
	Next() (int64, error)
}

// Tokens 是簽發給客戶端的一組 token。
type Tokens struct {
	UserID           int64
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

type Service struct {
	pool       *pgxpool.Pool
	ids        IDGenerator
	issuer     *token.Issuer
	refreshTTL time.Duration
	hashParams password.Params
	dummyHash  string
	now        func() time.Time
}

func New(pool *pgxpool.Pool, ids IDGenerator, issuer *token.Issuer, refreshTTL time.Duration) (*Service, error) {
	return newService(pool, ids, issuer, refreshTTL, password.Default)
}

func newService(pool *pgxpool.Pool, ids IDGenerator, issuer *token.Issuer, refreshTTL time.Duration, p password.Params) (*Service, error) {
	// 登入時 email 不存在也要做一次雜湊比對，避免以回應時間判斷帳號是否存在。
	dummy, err := password.Hash("dummy-password-for-timing", p)
	if err != nil {
		return nil, err
	}
	return &Service{
		pool:       pool,
		ids:        ids,
		issuer:     issuer,
		refreshTTL: refreshTTL,
		hashParams: p,
		dummyHash:  dummy,
		now:        time.Now,
	}, nil
}

// Register 建立帳號、發出 UserRegistered 事件，並直接登入。
func (s *Service) Register(ctx context.Context, email, pw string) (Tokens, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return Tokens{}, err
	}
	if err := validatePassword(pw); err != nil {
		return Tokens{}, err
	}
	hash, err := password.Hash(pw, s.hashParams)
	if err != nil {
		return Tokens{}, err
	}
	userID, err := s.ids.Next()
	if err != nil {
		return Tokens{}, err
	}
	eventID, err := s.ids.Next()
	if err != nil {
		return Tokens{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)

	var out Tokens
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		err := q.CreateCredential(ctx, store.CreateCredentialParams{
			UserID: userID, Email: email, PasswordHash: hash, CreatedAt: now,
		})
		if isUniqueViolation(err) {
			return ErrEmailTaken
		}
		if err != nil {
			return fmt.Errorf("insert credential: %w", err)
		}
		if err := outbox.Enqueue(ctx, tx, outbox.Message{
			ID:    eventID,
			Topic: TopicAuthEvents,
			Key:   []byte(strconv.FormatInt(userID, 10)),
			Event: &eventsv1.UserRegistered{
				EventId:    eventID,
				UserId:     userID,
				CreateTime: timestamppb.New(now),
			},
		}); err != nil {
			return err
		}
		out, err = s.issue(ctx, q, userID, 0)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	return out, nil
}

// Login 驗證 email + 密碼並簽發新的 token 組（新的 family）。
func (s *Service) Login(ctx context.Context, email, pw string) (Tokens, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		// 格式錯誤一律當作帳密錯誤，不透露細節。
		_, _ = password.Verify(pw, s.dummyHash)
		return Tokens{}, ErrInvalidCredentials
	}
	q := store.New(s.pool)
	cred, err := q.GetCredentialByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = password.Verify(pw, s.dummyHash)
		return Tokens{}, ErrInvalidCredentials
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("get credential: %w", err)
	}
	ok, err := password.Verify(pw, cred.PasswordHash)
	if err != nil {
		return Tokens{}, fmt.Errorf("verify password: %w", err)
	}
	if !ok {
		return Tokens{}, ErrInvalidCredentials
	}
	return s.issue(ctx, q, cred.UserID, 0)
}

// Refresh 以 refresh token 換發新 token 組，並撤銷舊的（rotation）。
// 已撤銷的 token 被再次使用時，撤銷整個 family（可能已外洩）。
func (s *Service) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	if refresh == "" {
		return Tokens{}, ErrInvalidRefreshToken
	}
	now := s.now().UTC()
	var (
		out          Tokens
		reuseFamily  int64
		reuseUserID  int64
		reuseRevoked int64
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, token.HashRefreshToken(refresh))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidRefreshToken
		}
		if err != nil {
			return fmt.Errorf("get refresh token: %w", err)
		}
		if rt.RevokedAt.Valid {
			// 重複使用：撤銷整個 family 並 commit，再回報錯誤。
			n, err := q.RevokeRefreshTokenFamily(ctx, store.RevokeRefreshTokenFamilyParams{
				RevokedAt: now, FamilyID: rt.FamilyID,
			})
			if err != nil {
				return fmt.Errorf("revoke family: %w", err)
			}
			reuseFamily, reuseUserID, reuseRevoked = rt.FamilyID, rt.UserID, n
			return nil
		}
		if !now.Before(rt.ExpiresAt) {
			return ErrInvalidRefreshToken
		}
		if err := q.RevokeRefreshToken(ctx, store.RevokeRefreshTokenParams{RevokedAt: now, ID: rt.ID}); err != nil {
			return fmt.Errorf("revoke refresh token: %w", err)
		}
		out, err = s.issue(ctx, q, rt.UserID, rt.FamilyID)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	if reuseFamily != 0 {
		slog.WarnContext(ctx, "refresh token reuse detected; family revoked",
			"user_id", reuseUserID, "family_id", reuseFamily, "revoked", reuseRevoked)
		return Tokens{}, ErrInvalidRefreshToken
	}
	return out, nil
}

// Logout 撤銷 refresh token 所屬的 family。token 無效時也視為成功（冪等）。
func (s *Service) Logout(ctx context.Context, refresh string) error {
	if refresh == "" {
		return nil
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, token.HashRefreshToken(refresh))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get refresh token: %w", err)
		}
		_, err = q.RevokeRefreshTokenFamily(ctx, store.RevokeRefreshTokenFamilyParams{
			RevokedAt: s.now().UTC(), FamilyID: rt.FamilyID,
		})
		return err
	})
}

// DeleteExpired 刪除已過期的 refresh token，回傳刪除筆數。
func (s *Service) DeleteExpired(ctx context.Context) (int64, error) {
	return store.New(s.pool).DeleteExpiredRefreshTokens(ctx, s.now().UTC())
}

// issue 簽發 access token 並建立 refresh token。familyID 為 0 時開新 family（新登入）。
func (s *Service) issue(ctx context.Context, q *store.Queries, userID, familyID int64) (Tokens, error) {
	access, accessExp, err := s.issuer.Issue(userID)
	if err != nil {
		return Tokens{}, err
	}
	plain, hash, err := token.NewRefreshToken()
	if err != nil {
		return Tokens{}, err
	}
	id, err := s.ids.Next()
	if err != nil {
		return Tokens{}, err
	}
	if familyID == 0 {
		familyID = id
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	exp := now.Add(s.refreshTTL)
	if err := q.CreateRefreshToken(ctx, store.CreateRefreshTokenParams{
		ID: id, UserID: userID, FamilyID: familyID, TokenHash: hash, CreatedAt: now, ExpiresAt: exp,
	}); err != nil {
		return Tokens{}, fmt.Errorf("insert refresh token: %w", err)
	}
	return Tokens{
		UserID:           userID,
		AccessToken:      access,
		AccessExpiresAt:  accessExp,
		RefreshToken:     plain,
		RefreshExpiresAt: exp,
	}, nil
}

func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(email) > MaxEmailLen {
		return "", fmt.Errorf("%w: invalid email", ErrInvalidArgument)
	}
	addr, err := mail.ParseAddress(email)
	// 只接受單純的 addr-spec（拒絕 "Name <a@b>" 這類格式）。
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return "", fmt.Errorf("%w: invalid email", ErrInvalidArgument)
	}
	return email, nil
}

func validatePassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen || n > MaxPasswordLen {
		return fmt.Errorf("%w: password must be %d-%d characters", ErrInvalidArgument, MinPasswordLen, MaxPasswordLen)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
