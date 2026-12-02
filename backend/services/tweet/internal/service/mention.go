package service

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	userv1 "github.com/twitterlike/backend/gen/twitterlike/user/v1"
)

// MaxMentions 是一則貼文最多連結（並通知）的不同使用者數。
const MaxMentions = 10

// handle 規則與 user 服務一致：4–15 個英數字或底線。
const minHandleLen, maxHandleLen = 4, 15

// Users 依 handle 查詢使用者（user 服務）。
type Users interface {
	BatchGetProfilesByHandle(context.Context, *userv1.BatchGetProfilesByHandleRequest) (*userv1.BatchGetProfilesByHandleResponse, error)
}

// WithUsers 啟用 @提及解析；未設定時貼文不連結任何提及。
func (s *Service) WithUsers(u Users) *Service {
	s.users = u
	return s
}

// Mention 是 text 中一個連結到使用者的 @提及；Start、End 以 code point 計算，[Start, End) 含 @。
type Mention struct {
	UserID     int64
	Start, End int32
}

// Mentions 回傳貼文中的 @提及，依出現順序。
func (v View) Mentions() []Mention {
	out := make([]Mention, 0, len(v.MentionUserIds))
	for i, id := range v.MentionUserIds {
		if 2*i+1 >= len(v.MentionRanges) {
			break
		}
		out = append(out, Mention{UserID: id, Start: v.MentionRanges[2*i], End: v.MentionRanges[2*i+1]})
	}
	return out
}

type mentionSpan struct {
	handle     string // 小寫、不含 @
	start, end int32  // code point
}

func isHandleByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// findMentions 找出 text 中所有形如 @handle 的片段。@ 前面不能緊接字母、數字、底線或 @（排除 email 等），
// 後面的英數字串必須剛好是合法長度的 handle。
func findMentions(text string) []mentionSpan {
	var out []mentionSpan
	var prev rune
	cp := int32(0) // 目前位置的 code point 索引
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == '@' && !(unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '@') {
			j := i + 1
			for j < len(text) && isHandleByte(text[j]) {
				j++
			}
			if n := j - i - 1; n >= minHandleLen && n <= maxHandleLen {
				out = append(out, mentionSpan{handle: strings.ToLower(text[i+1 : j]), start: cp, end: cp + int32(n) + 1})
			}
			// handle 都是 ASCII，直接跳過整段（不論是否合法）
			cp += int32(j - i)
			prev = rune(text[j-1])
			i = j
			continue
		}
		prev = r
		cp++
		i += size
	}
	return out
}

// resolveMentions 解析 text 中的 @提及：取前 MaxMentions 個不同的 handle 向 user 服務查詢，
// 回傳每次出現的使用者與範圍（找不到的略過），以及不重複的使用者。
func (s *Service) resolveMentions(ctx context.Context, text string) (ids []int64, ranges []int32, unique []int64, err error) {
	spans := findMentions(text)
	if len(spans) == 0 || s.users == nil {
		return nil, nil, nil, nil
	}
	var handles []string
	wanted := map[string]bool{}
	for _, sp := range spans {
		if !wanted[sp.handle] && len(handles) < MaxMentions {
			wanted[sp.handle] = true
			handles = append(handles, sp.handle)
		}
	}
	resp, err := s.users.BatchGetProfilesByHandle(ctx, &userv1.BatchGetProfilesByHandleRequest{Handles: handles})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: resolve mentions: %w", ErrUpstream, err)
	}
	byHandle := map[string]int64{}
	for _, p := range resp.GetProfiles() {
		byHandle[strings.ToLower(p.GetHandle())] = p.GetUserId()
	}
	seen := map[int64]bool{}
	for _, sp := range spans {
		id, ok := byHandle[sp.handle]
		if !ok || !wanted[sp.handle] {
			continue
		}
		ids = append(ids, id)
		ranges = append(ranges, sp.start, sp.end)
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return ids, ranges, unique, nil
}
