package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func ptr[T any](v T) *T { return &v }

func TestLists(t *testing.T) {
	svc, ctx := setup(t, 1, 2, 3, 4)

	// 驗證
	for name, n := range map[string]string{"blank": "  ", "long": strings.Repeat("字", MaxListNameLen+1), "newline": "a\nb"} {
		if _, err := svc.CreateList(ctx, 1, n, "", false); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s name: err = %v", name, err)
		}
	}
	pub, err := svc.CreateList(ctx, 1, " 科技 ", "新聞", false)
	if err != nil || pub.Name != "科技" {
		t.Fatalf("create = %+v, %v", pub, err)
	}
	priv, err := svc.CreateList(ctx, 1, "私人", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// 私人列表：別人看不到（NOT_FOUND），公開列表任何人都看得到
	if _, err := svc.GetList(ctx, 2, priv.ID); !errors.Is(err, ErrListNotFound) {
		t.Errorf("other gets private: err = %v", err)
	}
	if _, err := svc.GetList(ctx, 0, pub.ID); err != nil {
		t.Errorf("anon gets public: err = %v", err)
	}
	if ls, _ := svc.ListsOf(ctx, 2, 1); len(ls) != 1 || ls[0].ID != pub.ID {
		t.Errorf("lists of 1 seen by 2 = %+v", ls)
	}
	if ls, _ := svc.ListsOf(ctx, 1, 1); len(ls) != 2 || ls[0].ID != priv.ID {
		t.Errorf("own lists = %+v", ls)
	}

	// 只有擁有者能修改
	if _, err := svc.UpdateList(ctx, 2, pub.ID, ListUpdate{Name: ptr("x")}); !errors.Is(err, ErrNotListOwner) {
		t.Errorf("other updates public: err = %v", err)
	}
	if _, err := svc.UpdateList(ctx, 2, priv.ID, ListUpdate{Name: ptr("x")}); !errors.Is(err, ErrListNotFound) {
		t.Errorf("other updates private: err = %v", err)
	}
	if l, err := svc.UpdateList(ctx, 1, pub.ID, ListUpdate{Description: ptr("改過"), Private: ptr(true)}); err != nil || l.Description != "改過" || !l.Private || l.Name != "科技" {
		t.Errorf("update = %+v, %v", l, err)
	}
	_, _ = svc.UpdateList(ctx, 1, pub.ID, ListUpdate{Private: ptr(false)})

	// 成員
	for _, u := range []int64{2, 3, 2} {
		if err := svc.AddListMember(ctx, 1, pub.ID, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.AddListMember(ctx, 1, pub.ID, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: err = %v", err)
	}
	if err := svc.AddListMember(ctx, 2, pub.ID, 4); !errors.Is(err, ErrNotListOwner) {
		t.Errorf("other adds: err = %v", err)
	}
	p, err := svc.ListMembers(ctx, 0, pub.ID, 1, "")
	if err != nil || len(p.UserIDs) != 1 || p.UserIDs[0] != 3 || p.NextPageToken == "" {
		t.Fatalf("members page 1 = %+v, %v", p, err)
	}
	if p, _ = svc.ListMembers(ctx, 0, pub.ID, 1, p.NextPageToken); len(p.UserIDs) != 1 || p.UserIDs[0] != 2 {
		t.Errorf("members page 2 = %+v", p)
	}
	if l, _ := svc.GetList(ctx, 0, pub.ID); l.MemberCount != 2 {
		t.Errorf("member count = %d", l.MemberCount)
	}
	ms, err := svc.OwnListsFor(ctx, 1, 2)
	if err != nil || len(ms) != 2 || ms[0].IsMember || !ms[1].IsMember {
		t.Errorf("own lists for 2 = %+v, %v", ms, err)
	}

	// 封鎖：雙方從彼此的列表移除，之後不能加入
	if err := svc.Block(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	if l, _ := svc.GetList(ctx, 0, pub.ID); l.MemberCount != 1 {
		t.Errorf("member count after block = %d", l.MemberCount)
	}
	if err := svc.AddListMember(ctx, 1, pub.ID, 2); !errors.Is(err, ErrBlocked) {
		t.Errorf("add blocked: err = %v", err)
	}

	if err := svc.RemoveListMember(ctx, 1, pub.ID, 3); err != nil {
		t.Fatal(err)
	}
	if l, _ := svc.GetList(ctx, 0, pub.ID); l.MemberCount != 0 {
		t.Errorf("member count after remove = %d", l.MemberCount)
	}

	// 刪除
	if err := svc.DeleteList(ctx, 1, priv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetList(ctx, 1, priv.ID); !errors.Is(err, ErrListNotFound) {
		t.Errorf("deleted: err = %v", err)
	}
}

func TestListLimits(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	var first List
	for i := range MaxListsPerUser {
		l, err := svc.CreateList(ctx, 1, "l", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = l
		}
	}
	if _, err := svc.CreateList(ctx, 1, "one more", "", false); !errors.Is(err, ErrListLimit) {
		t.Errorf("over list limit: err = %v", err)
	}
	if _, err := svc.pool.Exec(ctx, `INSERT INTO list_members (list_id, user_id, id, created_at) SELECT $1, g, g, now() FROM generate_series(100, 199) g`, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddListMember(ctx, 1, first.ID, 2); !errors.Is(err, ErrListFull) {
		t.Errorf("full list: err = %v", err)
	}
}

func TestDeleteUserLists(t *testing.T) {
	svc, ctx := setup(t, 1, 2)
	a, _ := svc.CreateList(ctx, 1, "a", "", false)
	b, _ := svc.CreateList(ctx, 2, "b", "", false)
	_ = svc.AddListMember(ctx, 2, b.ID, 1)
	if err := pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error { return svc.DeleteUser(ctx, tx, 1) }); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetList(ctx, 1, a.ID); !errors.Is(err, ErrListNotFound) {
		t.Errorf("owned list after delete: err = %v", err)
	}
	if l, _ := svc.GetList(ctx, 2, b.ID); l.MemberCount != 0 {
		t.Errorf("membership after delete: %d", l.MemberCount)
	}
}
