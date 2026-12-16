package service

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxHashtagLen 是一個 #標籤（不含 #）最多的字元數；更長的不算標籤。
const MaxHashtagLen = 100

// Hashtag 是 text 中的一個 #標籤；Tag 不含 #、保留原文大小寫，Start、End 以 code point 計算，[Start, End) 含 #。
type Hashtag struct {
	Tag        string
	Start, End int32
}

func isHashtagRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// blocksHashtag 回報 # 緊接在 prev 之後時是否不算標籤（a#b、&#39;、##）。
func blocksHashtag(prev rune) bool {
	return isHashtagRune(prev) || prev == '&' || prev == '#' || prev == '＃'
}

// FindHashtags 找出 text 中的 #標籤（# 或全形 ＃）。# 前面不能緊接字母、數字、底線、& 或 #（排除 a#b、&#39; 等），
// 標籤由字母、數字、底線組成（中文等也算字母），至少要有一個不是數字或底線的字元（#123 不算）。
func FindHashtags(text string) []Hashtag {
	var out []Hashtag
	var prev rune
	cp := int32(0)
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if (r == '#' || r == '＃') && !blocksHashtag(prev) {
			j, n, word := i+size, int32(0), false
			for j < len(text) {
				c, sz := utf8.DecodeRuneInString(text[j:])
				if !isHashtagRune(c) {
					break
				}
				word = word || (c != '_' && !unicode.IsDigit(c)) // 不能全是數字與底線
				j += sz
				n++
			}
			if word && n <= MaxHashtagLen {
				out = append(out, Hashtag{Tag: text[i+size : j], Start: cp, End: cp + n + 1})
			}
			if n > 0 {
				prev, _ = utf8.DecodeLastRuneInString(text[:j])
			} else {
				prev = r
			}
			cp += n + 1
			i = j
			continue
		}
		prev = r
		cp++
		i += size
	}
	return out
}

// hashtagKeys 回傳不重複的小寫標籤（依第一次出現的順序），存進資料庫供搜尋。
func hashtagKeys(text string) []string {
	out := []string{}
	for _, h := range FindHashtags(text) {
		if k := strings.ToLower(h.Tag); !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// Hashtags 回傳貼文中的 #標籤，依出現順序。
func (v View) Hashtags() []Hashtag {
	return FindHashtags(v.Text)
}
