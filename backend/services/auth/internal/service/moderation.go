package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/store"
)

var (
	// ErrAccountSuspended：帳號已被停權，不能登入或換發 token。
	ErrAccountSuspended = errors.New("account is suspended")
	// ErrAccountNotFound：帳號不存在（停權、管理者設定用）。
	ErrAccountNotFound = errors.New("account not found")
)

// accessToken 簽發 access token：帶上管理者身分；停權的帳號回 ErrAccountSuspended。
func (s *Service) accessToken(ctx context.Context, q *store.Queries, userID int64, emailVerified bool) (string, time.Time, error) {
	f, err := q.GetAccessFlags(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("get access flags: %w", err)
	}
	if f.SuspendedAt.Valid {
		return "", time.Time{}, ErrAccountSuspended
	}
	return s.issuer.Issue(userID, emailVerified, f.IsAdmin)
}

// SetAdmin 設定 email 對應帳號的管理者身分（authctl 使用，只需要資料庫）。下次簽發 token 時生效。
func SetAdmin(ctx context.Context, db store.DBTX, email string, admin bool) error {
	email, err := normalizeEmail(email)
	if err != nil {
		return ErrAccountNotFound
	}
	n, err := store.New(db).SetAdminByEmail(ctx, store.SetAdminByEmailParams{Email: email, IsAdmin: admin})
	if err != nil {
		return fmt.Errorf("set admin: %w", err)
	}
	if n == 0 {
		return ErrAccountNotFound
	}
	return nil
}

// Suspend 停權：撤銷所有 refresh token，並發出 AccountSuspended。已停權時不動作。
func (s *Service) Suspend(ctx context.Context, userID int64) error {
	return s.setSuspended(ctx, userID, true)
}

// Unsuspend 解除停權，並發出 AccountUnsuspended。未停權時不動作。
func (s *Service) Unsuspend(ctx context.Context, userID int64) error {
	return s.setSuspended(ctx, userID, false)
}

func (s *Service) setSuspended(ctx context.Context, userID int64, suspend bool) error {
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if ok, err := q.CredentialExists(ctx, userID); err != nil {
			return fmt.Errorf("check account: %w", err)
		} else if !ok {
			return ErrAccountNotFound
		}
		var (
			n   int64
			ev  proto.Message
			err error
		)
		if suspend {
			if n, err = q.SuspendCredential(ctx, store.SuspendCredentialParams{UserID: userID, SuspendedAt: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
				return fmt.Errorf("suspend: %w", err)
			}
			if _, err := q.RevokeAllRefreshTokensForUser(ctx, store.RevokeAllRefreshTokensForUserParams{UserID: userID, RevokedAt: now}); err != nil {
				return fmt.Errorf("revoke tokens: %w", err)
			}
			ev = &eventsv1.AccountSuspended{UserId: userID, CreateTime: timestamppb.New(now)}
		} else {
			if n, err = q.UnsuspendCredential(ctx, userID); err != nil {
				return fmt.Errorf("unsuspend: %w", err)
			}
			ev = &eventsv1.AccountUnsuspended{UserId: userID, CreateTime: timestamppb.New(now)}
		}
		if n == 0 {
			return nil
		}
		// 事件 ID 在更新（取得列鎖）之後才產生：同一帳號的停權事件依 ID 排序即為實際順序（見 RepublishSuspensions）
		eventID, err := s.ids.Next()
		if err != nil {
			return fmt.Errorf("generate event id: %w", err)
		}
		switch e := ev.(type) {
		case *eventsv1.AccountSuspended:
			e.EventId = eventID
		case *eventsv1.AccountUnsuspended:
			e.EventId = eventID
		}
		return outbox.Enqueue(ctx, tx, outbox.Message{
			ID: eventID, Topic: TopicAuthEvents, Key: []byte(strconv.FormatInt(userID, 10)), Event: ev,
		})
	})
}

// RepublishSuspensions 為目前停權中的帳號重新發出 AccountSuspended（create_time 為原本的停權時間），回傳筆數。
// authctl 使用：讓之後才開始維護停權副本的服務（或副本遺失時）補齊資料；各消費端的處理都是冪等的。
// 鎖住停權中的列後才產生事件 ID，同時進行的解除停權事件一定排在後面。
func RepublishSuspensions(ctx context.Context, pool *pgxpool.Pool, ids IDGenerator) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := store.New(tx).LockSuspendedCredentials(ctx)
		if err != nil {
			return fmt.Errorf("list suspended: %w", err)
		}
		for _, r := range rows {
			eventID, err := ids.Next()
			if err != nil {
				return fmt.Errorf("generate event id: %w", err)
			}
			err = outbox.Enqueue(ctx, tx, outbox.Message{
				ID: eventID, Topic: TopicAuthEvents, Key: []byte(strconv.FormatInt(r.UserID, 10)),
				Event: &eventsv1.AccountSuspended{EventId: eventID, UserId: r.UserID, CreateTime: timestamppb.New(r.SuspendedAt.Time)},
			})
			if err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}
