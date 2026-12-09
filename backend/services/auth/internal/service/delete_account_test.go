package service

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
)

func TestDeleteAccount(t *testing.T) {
	svc, _ := newTestService(t)
	svc.WithGoogle(fakeGoogle{
		"g-only":  gClaims("g-only", "gonly@gmail.com"),
		"g-other": gClaims("g-other", "other@gmail.com"),
	})
	ctx := context.Background()

	pw, err := svc.Register(ctx, "pw@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	gonly, _, err := svc.SignInWithGoogle(ctx, "g-only", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = svc.SignInWithGoogle(ctx, "g-other", "")

	for name, c := range map[string]struct {
		user          int64
		pw, googleTok string
	}{
		"no credentials":            {pw.UserID, "", ""},
		"wrong password":            {pw.UserID, "wrong password", ""},
		"google not linked":         {pw.UserID, "", "g-only"},
		"google-only with password": {gonly.UserID, "anything", ""},
		"other google account":      {gonly.UserID, "", "g-other"},
		"invalid google token":      {gonly.UserID, "", "forged"},
	} {
		if err := svc.DeleteAccount(ctx, c.user, c.pw, c.googleTok, ""); !errors.Is(err, ErrReauthFailed) {
			t.Errorf("%s: err = %v, want ErrReauthFailed", name, err)
		}
	}
	if _, err := svc.GetAccount(ctx, pw.UserID); err != nil {
		t.Fatal("account deleted by a failed attempt")
	}

	if err := svc.DeleteAccount(ctx, pw.UserID, "correct horse", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAccount(ctx, gonly.UserID, "", "g-only", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAccount(ctx, pw.UserID, "correct horse", "", ""); !errors.Is(err, ErrReauthFailed) {
		t.Errorf("delete twice: err = %v", err)
	}

	if _, err := svc.Login(ctx, "pw@example.com", "correct horse"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("login after delete: err = %v", err)
	}
	if _, err := svc.Refresh(ctx, pw.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("refresh after delete: err = %v", err)
	}
	// 同一個 Google 帳號再次登入會建立新帳號（舊帳號已不存在）
	again, newUser, err := svc.SignInWithGoogle(ctx, "g-only", "")
	if err != nil || !newUser || again.UserID == gonly.UserID {
		t.Errorf("google sign-in after delete: %+v newUser=%v err=%v", again, newUser, err)
	}

	rows, _ := svc.pool.Query(ctx, `SELECT payload FROM outbox WHERE event_type = 'twitterlike.events.v1.UserDeleted' ORDER BY id`)
	defer rows.Close()
	var got []int64
	for rows.Next() {
		var payload []byte
		_ = rows.Scan(&payload)
		var ev eventsv1.UserDeleted
		_ = proto.Unmarshal(payload, &ev)
		if ev.GetReason() != eventsv1.UserDeletedReason_USER_DELETED_REASON_USER_REQUESTED {
			t.Errorf("reason = %v", ev.GetReason())
		}
		got = append(got, ev.GetUserId())
	}
	if len(got) != 2 || got[0] != pw.UserID || got[1] != gonly.UserID {
		t.Errorf("UserDeleted events for %v", got)
	}
}
