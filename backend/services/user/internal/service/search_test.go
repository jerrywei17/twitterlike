package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSearch(t *testing.T) {
	svc, ctx := setup(t) // alice_h (1), bob_h (2)
	add := func(id int64, handle, name string) {
		t.Helper()
		restore := SetRandHandleForTest(svc, func() string { return handle })
		defer restore()
		if err := pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error {
			return svc.CreateFromRegistration(ctx, tx, id, name, "", time.Now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(3, "Malice", "")
	add(4, "zed_1", "Alice 王")
	add(5, "alice", "")
	add(6, "pct_x", "100% 純_度")
	add(7, "wang_x", "小王子")

	handles := func(query string) []string {
		t.Helper()
		p, err := svc.Search(ctx, query, 0, "")
		if err != nil {
			t.Fatalf("Search(%q): %v", query, err)
		}
		var out []string
		for _, x := range p.Profiles {
			out = append(out, x.Handle)
		}
		return out
	}
	tests := map[string]string{
		// 完全相符 → handle 開頭 → 顯示名稱開頭 → 其他（依 handle）
		"ALICE":  "alice alice_h zed_1 Malice",
		"@alice": "alice alice_h zed_1 Malice",
		"王":      "wang_x zed_1",
		"王子":     "wang_x",
		// 萬用字元照字面比對
		"%":      "pct_x",
		"純_度":    "pct_x",
		"_h":     "alice_h bob_h",
		"nobody": "",
	}
	for q, want := range tests {
		if got := strings.Join(handles(q), " "); got != want {
			t.Errorf("Search(%q) = %q, want %q", q, got, want)
		}
	}

	// 分頁
	var got []string
	token := ""
	for range 10 {
		p, err := svc.Search(ctx, "a", 2, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range p.Profiles {
			got = append(got, x.Handle)
		}
		if token = p.NextPageToken; token == "" {
			break
		}
	}
	if want := handles("a"); strings.Join(got, " ") != strings.Join(want, " ") || len(want) != 5 {
		t.Errorf("paged = %v, want %v", got, want)
	}

	for _, bad := range []struct {
		q     string
		size  int32
		token string
	}{
		{"", 0, ""}, {"  @ ", 0, ""}, {strings.Repeat("a", MaxSearchQueryLen+1), 0, ""},
		{"a", MaxSearchPageSize + 1, ""}, {"a", -1, ""}, {"a", 0, "bogus"},
	} {
		if _, err := svc.Search(ctx, bad.q, bad.size, bad.token); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("Search(%q, %d, %q) err = %v", bad.q, bad.size, bad.token, err)
		}
	}
}
