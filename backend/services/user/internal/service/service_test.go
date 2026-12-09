package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/services/user/migrations"
)

// ids 產生測試中 outbox 事件的 ID。
var ids, _ = idgen.New(1)

func TestValidateHandle(t *testing.T) {
	tests := map[string]string{
		"alice":            "",
		"Alice_99":         "",
		"abcd":             "",
		"abcdefghijklmno":  "",
		"abc":              ReasonInvalid,
		"abcdefghijklmnop": ReasonInvalid,
		"al ice":           ReasonInvalid,
		"alice!":           ReasonInvalid,
		"愛麗絲愛麗絲":           ReasonInvalid,
		"Admin":            ReasonReserved,
		"settings":         ReasonReserved,
		"lists":            ReasonReserved,
		"TwitterLikeNews":  ReasonReserved,
	}
	for h, want := range tests {
		if got := validateHandle(h); got != want {
			t.Errorf("validateHandle(%q) = %q, want %q", h, got, want)
		}
	}
	for range 100 {
		if h := randomHandle(); validateHandle(h) != "" {
			t.Fatalf("random handle %q is not valid", h)
		}
	}
}

func setup(t *testing.T) (*Service, context.Context) {
	t.Helper()
	pool := pgtest.New(t, migrations.FS)
	svc := New(pool, ids)
	ctx := context.Background()
	for i, h := range []string{"alice_h", "bob_h"} {
		id := int64(i + 1)
		restore := SetRandHandleForTest(svc, func() string { return h })
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return svc.CreateFromRegistration(ctx, tx, id, "", "", time.Now())
		})
		restore()
		if err != nil {
			t.Fatal(err)
		}
	}
	return svc, ctx
}

func TestProfiles(t *testing.T) {
	svc, ctx := setup(t)

	t.Run("get me before profile exists", func(t *testing.T) {
		if _, err := svc.GetMe(ctx, 999); !errors.Is(err, ErrProfileNotReady) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("get by handle is case-insensitive and accepts @", func(t *testing.T) {
		for _, h := range []string{"ALICE_H", "@alice_h", " alice_h "} {
			p, err := svc.GetByHandle(ctx, h)
			if err != nil || p.UserID != 1 {
				t.Errorf("GetByHandle(%q) = %d, %v", h, p.UserID, err)
			}
		}
		if _, err := svc.GetByHandle(ctx, "x"); !errors.Is(err, ErrNotFound) {
			t.Errorf("invalid handle: err = %v", err)
		}
	})

	t.Run("batch get by handle", func(t *testing.T) {
		ps, err := svc.BatchGetByHandle(ctx, []string{"ALICE_H", "@alice_h", "x", "nobody_here"})
		if err != nil || len(ps) != 1 || ps[0].UserID != 1 {
			t.Fatalf("got %+v, %v", ps, err)
		}
	})

	t.Run("update profile partially", func(t *testing.T) {
		p, err := svc.UpdateProfile(ctx, 1, ptr("  Alice  "), nil)
		if err != nil || p.DisplayName != "Alice" || p.Bio != "" {
			t.Fatalf("got %+v, %v", p, err)
		}
		p, err = svc.UpdateProfile(ctx, 1, nil, ptr("line1\nline2"))
		if err != nil || p.DisplayName != "Alice" || p.Bio != "line1\nline2" {
			t.Fatalf("got %+v, %v", p, err)
		}
		p, err = svc.UpdateProfile(ctx, 1, ptr(""), nil) // 清空
		if err != nil || p.DisplayName != "" {
			t.Fatalf("clear: %+v, %v", p, err)
		}
		bad := map[string][2]*string{
			"name too long":    {ptr(strings.Repeat("a", MaxDisplayNameLen+1)), nil},
			"name newline":     {ptr("a\nb"), nil},
			"bio too long":     {nil, ptr(strings.Repeat("字", MaxBioLen+1))},
			"bio control char": {nil, ptr("a\x00b")},
		}
		for name, in := range bad {
			if _, err := svc.UpdateProfile(ctx, 1, in[0], in[1]); !errors.Is(err, ErrInvalidArgument) {
				t.Errorf("%s: err = %v", name, err)
			}
		}
		if _, err := svc.UpdateProfile(ctx, 999, ptr("x"), nil); !errors.Is(err, ErrProfileNotReady) {
			t.Errorf("missing profile: err = %v", err)
		}
	})

	t.Run("change handle", func(t *testing.T) {
		if _, err := svc.ChangeHandle(ctx, 1, "BOB_H"); !errors.Is(err, ErrHandleTaken) {
			t.Errorf("taken (case-insensitive): err = %v", err)
		}
		for _, h := range []string{"ab", "admin", "has space"} {
			if _, err := svc.ChangeHandle(ctx, 1, h); !errors.Is(err, ErrInvalidArgument) {
				t.Errorf("%q: err = %v", h, err)
			}
		}
		p, err := svc.ChangeHandle(ctx, 1, "@Alice_H") // 只改大小寫
		if err != nil || p.Handle != "Alice_H" {
			t.Fatalf("case change: %+v, %v", p, err)
		}
		p, err = svc.ChangeHandle(ctx, 1, "alice2026")
		if err != nil || p.Handle != "alice2026" {
			t.Fatalf("change: %+v, %v", p, err)
		}
		// 舊 handle 釋出
		if ok, _, _ := svc.CheckHandle(ctx, 0, "alice_h"); !ok {
			t.Error("old handle not released")
		}
	})

	t.Run("check handle", func(t *testing.T) {
		cases := []struct {
			caller int64
			handle string
			ok     bool
			reason string
		}{
			{0, "brand_new", true, ""},
			{0, "BOB_H", false, ReasonTaken},
			{2, "bob_h", true, ""}, // 自己的 handle
			{0, "x", false, ReasonInvalid},
			{0, "support", false, ReasonReserved},
		}
		for _, c := range cases {
			ok, reason, err := svc.CheckHandle(ctx, c.caller, c.handle)
			if err != nil || ok != c.ok || reason != c.reason {
				t.Errorf("CheckHandle(%d, %q) = %v, %q, %v", c.caller, c.handle, ok, reason, err)
			}
		}
	})

	t.Run("batch get", func(t *testing.T) {
		ps, err := svc.BatchGet(ctx, []int64{2, 999, 1, 2})
		if err != nil || len(ps) != 2 || ps[0].UserID != 2 || ps[1].UserID != 1 {
			t.Fatalf("got %v, %v", ps, err)
		}
		if _, err := svc.BatchGet(ctx, make([]int64, MaxBatchSize+1)); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("too many: err = %v", err)
		}
	})
}

func ptr(s string) *string { return &s }
