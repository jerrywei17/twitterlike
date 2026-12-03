package service

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestSearchTerms(t *testing.T) {
	got, err := searchTerms("  a  Hello hello 世界 ")
	if err != nil || strings.Join(got, "|") != "Hello|世界|a" {
		t.Errorf("searchTerms = %q, %v", got, err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("字", MaxSearchQueryLen+1), "a b c d e f g h i j k", "\xff"} {
		if _, err := searchTerms(bad); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("searchTerms(%q) err = %v", bad, err)
		}
	}
}

func TestSearch(t *testing.T) {
	svc, ctx := newSvc(t)
	post := func(author int64, text string) int64 {
		t.Helper()
		v, err := svc.Create(ctx, author, text, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	a := post(1, "今天天氣很好 Go 語言")
	b := post(2, "go 是一種程式語言")
	c := post(3, "100% 確定_沒錯")
	d := post(1, "GOLANG 天氣")
	if _, err := svc.Retweet(ctx, 4, a); err != nil { // 轉推不會出現在結果中
		t.Fatal(err)
	}

	search := func(viewer int64, q string) []int64 {
		t.Helper()
		p, err := svc.Search(ctx, viewer, q, 0, "")
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		var ids []int64
		for _, v := range p.Tweets {
			ids = append(ids, v.Tweet.ID)
		}
		return ids
	}
	tests := []struct {
		q    string
		want []int64
	}{
		{"go", []int64{d, b, a}}, // 不分大小寫，最新在前
		{"天氣 go", []int64{d, a}},
		{"語言", []int64{b, a}},
		{"%", []int64{c}},
		{"定_沒", []int64{c}},
		{"_", []int64{c}},
		{"沒有這個", nil},
	}
	for _, tt := range tests {
		if got := search(0, tt.q); !slices.Equal(got, tt.want) {
			t.Errorf("Search(%q) = %v, want %v", tt.q, got, tt.want)
		}
	}

	// 分頁
	p1, err := svc.Search(ctx, 0, "go", 2, "")
	if err != nil || !slices.Equal(ids(p1.Tweets), []int64{d, b}) || p1.NextPageToken == "" {
		t.Fatalf("page 1 = %v %q %v", ids(p1.Tweets), p1.NextPageToken, err)
	}
	p2, err := svc.Search(ctx, 0, "go", 2, p1.NextPageToken)
	if err != nil || !slices.Equal(ids(p2.Tweets), []int64{a}) || p2.NextPageToken != "" {
		t.Fatalf("page 2 = %v %q %v", ids(p2.Tweets), p2.NextPageToken, err)
	}

	// 封鎖：任一方向都看不到對方的貼文
	if err := svc.Block(ctx, 5, 1); err != nil {
		t.Fatal(err)
	}
	if got := search(5, "go"); !slices.Equal(got, []int64{b}) {
		t.Errorf("blocker sees %v", got)
	}
	if got := search(1, "go"); !slices.Equal(got, []int64{d, b, a}) { // 自己的貼文仍在（被封鎖的是對方看不到）
		t.Errorf("author sees %v", got)
	}
}

func TestSearchHashtags(t *testing.T) {
	svc, ctx := newSvc(t)
	post := func(text string) int64 {
		t.Helper()
		v, err := svc.Create(ctx, 1, text, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	a := post("學 #Go 好開心")
	b := post("#golang 天氣好")
	c := post("今天 #go #天氣")
	d := post("沒有標籤的 go 天氣 #123")

	tests := []struct {
		q    string
		want []int64
	}{
		{"#go", []int64{c, a}},  // 完全相符、不分大小寫；#golang 不算
		{"＃GO", []int64{c, a}},  // 全形 ＃
		{"#go 天氣", []int64{c}},  // 標籤 + 文字
		{"#go #天氣", []int64{c}}, // 多個標籤
		{"#golang", []int64{b}},
		{"#123", []int64{d}}, // 不是標籤，當文字比對
		{"#不存在", nil},
	}
	for _, tt := range tests {
		p, err := svc.Search(ctx, 0, tt.q, 0, "")
		if err != nil {
			t.Fatalf("Search(%q): %v", tt.q, err)
		}
		if got := ids(p.Tweets); !slices.Equal(got, tt.want) {
			t.Errorf("Search(%q) = %v, want %v", tt.q, got, tt.want)
		}
	}

	// 讀取時附上標籤位置
	v, err := svc.Get(ctx, 0, a)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Hashtags(); !slices.Equal(got, []Hashtag{{"Go", 2, 5}}) {
		t.Errorf("Hashtags = %v", got)
	}
}

func ids(vs []View) []int64 {
	var out []int64
	for _, v := range vs {
		out = append(out, v.Tweet.ID)
	}
	return out
}
