// Package service 是 user 服務的業務邏輯：個人檔案與 handle。
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jerrywei17/twitterlike/backend/services/user/internal/store"
)

const (
	MaxDisplayNameLen = 50
	MaxBioLen         = 160
	MaxLocationLen    = 30
	MaxWebsiteLen     = 100
	MaxBatchSize      = 100
)

var (
	ErrNotFound        = errors.New("profile not found")
	ErrProfileNotReady = errors.New("profile is being created; retry shortly")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrHandleTaken     = errors.New("handle is already taken")
)

// TopicUserEvents 是 user 服務以 outbox 發出的事件（ProfileMediaReleased）。
const TopicUserEvents = "user.events.v1"

// IDGenerator 產生事件 ID。
type IDGenerator interface {
	Next() (int64, error)
}

type Service struct {
	pool       *pgxpool.Pool
	ids        IDGenerator
	now        func() time.Time
	randHandle func() string
	media      MediaClient
}

func New(pool *pgxpool.Pool, ids IDGenerator) *Service {
	return &Service{pool: pool, ids: ids, now: time.Now, randHandle: randomHandle}
}

// CreateFromRegistration 為新註冊的使用者建立個人檔案（handle 隨機產生）。在事件處理的交易中呼叫；
// 已存在則不動作（冪等）。隨機 handle 撞名時回傳錯誤，交易回滾後由消費端重試（會換一個 handle）。
func (s *Service) CreateFromRegistration(ctx context.Context, tx pgx.Tx, userID int64, displayName, avatarURL string, createdAt time.Time) error {
	displayName = sanitizeDisplayName(displayName)
	if !strings.HasPrefix(avatarURL, "https://") {
		avatarURL = ""
	}
	if createdAt.IsZero() {
		createdAt = s.now()
	}
	_, err := store.New(tx).CreateProfileIfAbsent(ctx, store.CreateProfileIfAbsentParams{
		UserID:      userID,
		Handle:      s.randHandle(),
		DisplayName: displayName,
		AvatarUrl:   avatarURL,
		CreatedAt:   createdAt.UTC().Truncate(time.Microsecond),
	})
	if err != nil {
		return fmt.Errorf("create profile: %w", err)
	}
	return nil
}

// SetProtected 更新受保護的標記（graph 的 UserProtectionChanged）；個人檔案不存在（已刪除）時不動作。
func (s *Service) SetProtected(ctx context.Context, tx pgx.Tx, userID int64, protected bool) error {
	if _, err := store.New(tx).SetProtected(ctx, store.SetProtectedParams{UserID: userID, Protected: protected}); err != nil {
		return fmt.Errorf("set protected: %w", err)
	}
	return nil
}

// SetSuspended 更新停權標記（auth 的 AccountSuspended／AccountUnsuspended）；個人檔案不存在時不動作。
func (s *Service) SetSuspended(ctx context.Context, tx pgx.Tx, userID int64, suspended bool) error {
	if _, err := store.New(tx).SetSuspended(ctx, store.SetSuspendedParams{UserID: userID, Suspended: suspended}); err != nil {
		return fmt.Errorf("set suspended: %w", err)
	}
	return nil
}

// DeleteUser 刪除個人檔案（冪等）。媒體檔由 media 服務處理 UserDeleted 時一併清除，不另外釋出。
func (s *Service) DeleteUser(ctx context.Context, tx pgx.Tx, userID int64) error {
	q := store.New(tx)
	if err := q.DeleteReleasedMediaOfUser(ctx, userID); err != nil {
		return fmt.Errorf("delete released media: %w", err)
	}
	return q.DeleteProfile(ctx, userID)
}

// GetMe 取得自己的個人檔案；尚未由事件建立時回傳 ErrProfileNotReady。
func (s *Service) GetMe(ctx context.Context, userID int64) (store.Profile, error) {
	p, err := s.Get(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return store.Profile{}, ErrProfileNotReady
	}
	return p, err
}

func (s *Service) Get(ctx context.Context, userID int64) (store.Profile, error) {
	p, err := store.New(s.pool).GetProfile(ctx, userID)
	return p, notFound(err)
}

func (s *Service) GetByHandle(ctx context.Context, handle string) (store.Profile, error) {
	handle = normalizeHandle(handle)
	if validateHandle(handle) == ReasonInvalid {
		return store.Profile{}, ErrNotFound
	}
	p, err := store.New(s.pool).GetProfileByHandle(ctx, handle)
	return p, notFound(err)
}

// BatchGet 依 ids 順序回傳找得到的個人檔案；重複的 ID 只回傳一次。
func (s *Service) BatchGet(ctx context.Context, ids []int64) ([]store.Profile, error) {
	if len(ids) > MaxBatchSize {
		return nil, fmt.Errorf("%w: at most %d ids", ErrInvalidArgument, MaxBatchSize)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := store.New(s.pool).GetProfiles(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get profiles: %w", err)
	}
	byID := make(map[int64]store.Profile, len(rows))
	for _, r := range rows {
		byID[r.UserID] = r
	}
	out := make([]store.Profile, 0, len(rows))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
			delete(byID, id)
		}
	}
	return out, nil
}

// BatchGetByHandle 依 handle（不分大小寫，可含開頭的 @）取得個人檔案；不合法或找不到的略過。
func (s *Service) BatchGetByHandle(ctx context.Context, handles []string) ([]store.Profile, error) {
	if len(handles) > MaxBatchSize {
		return nil, fmt.Errorf("%w: at most %d handles", ErrInvalidArgument, MaxBatchSize)
	}
	var keys []string
	for _, h := range handles {
		if h = normalizeHandle(h); validateHandle(h) != ReasonInvalid {
			keys = append(keys, strings.ToLower(h))
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := store.New(s.pool).GetProfilesByHandles(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("get profiles by handle: %w", err)
	}
	return rows, nil
}

// UpdateProfile 更新有提供（非 nil）的欄位。
func (s *Service) UpdateProfile(ctx context.Context, userID int64, displayName, bio *string) (store.Profile, error) {
	return s.UpdateProfileFields(ctx, userID, ProfileUpdate{DisplayName: displayName, Bio: bio})
}

// ProfileUpdate 是要更新的欄位；nil 表示不變。
type ProfileUpdate struct {
	DisplayName, Bio, Location, Website *string
}

// UpdateProfileFields 更新個人檔案的文字欄位（nil 的欄位不變，空字串表示清除）。
func (s *Service) UpdateProfileFields(ctx context.Context, userID int64, u ProfileUpdate) (store.Profile, error) {
	displayName, bio := u.DisplayName, u.Bio
	params := store.UpdateProfileParams{UserID: userID, UpdatedAt: s.now().UTC().Truncate(time.Microsecond)}
	if u.Location != nil {
		v := strings.TrimSpace(*u.Location)
		if utf8.RuneCountInString(v) > MaxLocationLen || hasControl(v, false) {
			return store.Profile{}, fmt.Errorf("%w: location must be at most %d characters without line breaks", ErrInvalidArgument, MaxLocationLen)
		}
		params.Location = pgtype.Text{String: v, Valid: true}
	}
	if u.Website != nil {
		v, err := normalizeWebsite(*u.Website)
		if err != nil {
			return store.Profile{}, err
		}
		params.Website = pgtype.Text{String: v, Valid: true}
	}
	if displayName != nil {
		v := strings.TrimSpace(*displayName)
		if utf8.RuneCountInString(v) > MaxDisplayNameLen || hasControl(v, false) {
			return store.Profile{}, fmt.Errorf("%w: display name must be at most %d characters without line breaks", ErrInvalidArgument, MaxDisplayNameLen)
		}
		params.DisplayName = pgtype.Text{String: v, Valid: true}
	}
	if bio != nil {
		v := strings.TrimSpace(*bio)
		if utf8.RuneCountInString(v) > MaxBioLen || hasControl(v, true) {
			return store.Profile{}, fmt.Errorf("%w: bio must be at most %d characters", ErrInvalidArgument, MaxBioLen)
		}
		params.Bio = pgtype.Text{String: v, Valid: true}
	}
	p, err := store.New(s.pool).UpdateProfile(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Profile{}, ErrProfileNotReady
	}
	if err != nil {
		return store.Profile{}, fmt.Errorf("update profile: %w", err)
	}
	return p, nil
}

// ChangeHandle 變更 handle（可只改大小寫）。
func (s *Service) ChangeHandle(ctx context.Context, userID int64, handle string) (store.Profile, error) {
	handle = normalizeHandle(handle)
	switch validateHandle(handle) {
	case ReasonInvalid:
		return store.Profile{}, fmt.Errorf("%w: handle must be %d-%d letters, digits or underscores", ErrInvalidArgument, MinHandleLen, MaxHandleLen)
	case ReasonReserved:
		return store.Profile{}, fmt.Errorf("%w: handle is reserved", ErrInvalidArgument)
	}
	p, err := store.New(s.pool).ChangeHandle(ctx, store.ChangeHandleParams{
		Handle: handle, UserID: userID, UpdatedAt: s.now().UTC().Truncate(time.Microsecond),
	})
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return store.Profile{}, ErrHandleTaken
	case errors.Is(err, pgx.ErrNoRows):
		return store.Profile{}, ErrProfileNotReady
	case err != nil:
		return store.Profile{}, fmt.Errorf("change handle: %w", err)
	}
	return p, nil
}

// CheckHandle 回傳 handle 是否可用與原因。callerID 為目前使用者（0 為匿名）；自己正在用的 handle 視為可用。
func (s *Service) CheckHandle(ctx context.Context, callerID int64, handle string) (bool, string, error) {
	handle = normalizeHandle(handle)
	if reason := validateHandle(handle); reason != "" {
		return false, reason, nil
	}
	owner, err := store.New(s.pool).HandleOwner(ctx, handle)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return true, "", nil
	case err != nil:
		return false, "", fmt.Errorf("check handle: %w", err)
	case owner == callerID:
		return true, "", nil
	default:
		return false, ReasonTaken, nil
	}
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("get profile: %w", err)
	}
	return nil
}

// hasControl 檢查控制字元；allowNewline 時允許 \n。
func hasControl(s string, allowNewline bool) bool {
	for _, r := range s {
		if r == '\n' && allowNewline {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// sanitizeDisplayName 處理第三方提供的名稱：去除控制字元、截斷長度。
func sanitizeDisplayName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if utf8.RuneCountInString(s) > MaxDisplayNameLen {
		s = string([]rune(s)[:MaxDisplayNameLen])
	}
	return strings.TrimSpace(s)
}
