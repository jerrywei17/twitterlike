package service

import (
	"slices"
	"strings"
	"testing"
)

func TestFindHashtags(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []Hashtag
	}{
		{"學 #Go 和 #台灣美食！", []Hashtag{{"Go", 2, 5}, {"台灣美食", 8, 13}}},
		{"#a_1,#b", []Hashtag{{"a_1", 0, 4}, {"b", 5, 7}}},
		{"全形＃標籤 也可以", []Hashtag{}}, // 前面緊接中文
		{"全形 ＃標籤 也可以", []Hashtag{{"標籤", 3, 6}}},
		{"😀 #emoji後", []Hashtag{{"emoji後", 2, 9}}},
		{"#123 #_ #1a", []Hashtag{{"1a", 8, 11}}}, // 純數字、純底線不算
		{"a#b &#39; ##c #", []Hashtag{}},
		{"(#tag)", []Hashtag{{"tag", 1, 5}}},
		{"#café #ก่า", []Hashtag{{"café", 0, 5}, {"ก่า", 6, 10}}}, // 組合符號（泰文聲調）也算
		{"#" + strings.Repeat("a", MaxHashtagLen+1) + " #ok", []Hashtag{{"ok", MaxHashtagLen + 3, MaxHashtagLen + 6}}},
	} {
		got := FindHashtags(tc.text)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("FindHashtags(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
	if got := hashtagKeys("#Go #go #GO #台灣"); !slices.Equal(got, []string{"go", "台灣"}) {
		t.Errorf("hashtagKeys = %v", got)
	}
}
