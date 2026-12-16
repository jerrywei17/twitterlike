package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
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

// blocksMention 回報 @ 緊接在 prev 之後時是否不算提及（email 的 a@b、@@）。
func blocksMention(prev rune) bool {
	return unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '@'
}

// findMentions 找出 text 中所有形如 @handle 的片段。@ 前面不能緊接字母、數字、底線或 @（排除 email 等），
// 後面的英數字串必須剛好是合法長度的 handle。
func findMentions(text string) []mentionSpan {
	var out []mentionSpan
	var prev rune
	cp := int32(0) // 目前位置的 code point 索引
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == '@' && !blocksMention(prev) {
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

// distinctHandles 回傳 spans 中前 MaxMentions 個不同的 handle。
func distinctHandles(spans []mentionSpan) []string {
	var handles []string
	seen := map[string]bool{}
	for _, sp := range spans {
		if !seen[sp.handle] && len(handles) < MaxMentions {
			seen[sp.handle] = true
			handles = append(handles, sp.handle)
		}
	}
	return handles
}

// linkSpans 依 byHandle（找不到的不在其中）回傳每次出現的使用者與範圍，以及不重複的使用者；只看前 MaxMentions 個不同的 handle。
func linkSpans(spans []mentionSpan, byHandle map[string]int64) (ids []int64, ranges []int32, unique []int64) {
	wanted := map[string]bool{}
	for _, h := range distinctHandles(spans) {
		wanted[h] = true
	}
	seen := map[int64]bool{}
	for _, sp := range spans {
		id, ok := byHandle[sp.handle]
		if !ok || id == 0 || !wanted[sp.handle] {
			continue
		}
		ids = append(ids, id)
		ranges = append(ranges, sp.start, sp.end)
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return ids, ranges, unique
}

// lookupHandles 向 user 服務查詢 handles（小寫），每次最多 maxHandlesReq 個；找不到的不在結果中。
func (s *Service) lookupHandles(ctx context.Context, handles []string) (map[string]int64, error) {
	out := make(map[string]int64, len(handles))
	for start := 0; start < len(handles); start += maxHandlesReq {
		chunk := handles[start:min(start+maxHandlesReq, len(handles))]
		resp, err := s.users.BatchGetProfilesByHandle(ctx, &userv1.BatchGetProfilesByHandleRequest{Handles: chunk})
		if err != nil {
			return nil, err
		}
		for _, p := range resp.GetProfiles() {
			out[strings.ToLower(p.GetHandle())] = p.GetUserId()
		}
	}
	return out, nil
}

// maxHandlesReq 是 user BatchGetProfilesByHandle 一次最多的 handle 數。
const maxHandlesReq = 100

// resolveMentions 在發文、編輯時解析 text 中的 @提及（不讀快取、但更新快取：要依此發出通知）：取前 MaxMentions 個不同的 handle 向 user 服務查詢，
// 回傳每次出現的使用者與範圍（找不到的略過），以及不重複的使用者。
func (s *Service) resolveMentions(ctx context.Context, text string) (ids []int64, ranges []int32, unique []int64, err error) {
	spans := findMentions(text)
	if len(spans) == 0 || s.users == nil {
		return nil, nil, nil, nil
	}
	handles := distinctHandles(spans)
	byHandle, err := s.lookupHandles(ctx, handles)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: resolve mentions: %w", ErrUpstream, err)
	}
	s.handles.put(handles, byHandle, s.now()) // 之後讀取（例如編輯後的 Get）與這次結果一致
	ids, ranges, unique = linkSpans(spans, byHandle)
	return ids, ranges, unique, nil
}

// MentionCacheTTL 是讀取時 handle → 使用者對照（含找不到）的快取時間：改名、註冊後最多這麼久才反映在舊貼文上。
const MentionCacheTTL = 30 * time.Second

// mentionCacheMax 是快取的最大筆數；滿了先清掉過期的，仍然滿就整個清空。
const mentionCacheMax = 50_000

// handleCache 是每個服務實例各自的 handle（小寫）→ 使用者對照；0 表示找不到。
type handleCache struct {
	mu sync.Mutex
	m  map[string]handleEntry
}

type handleEntry struct {
	userID int64
	exp    time.Time
}

func (c *handleCache) get(handles []string, now time.Time) (hit map[string]int64, miss []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	hit = make(map[string]int64, len(handles))
	for _, h := range handles {
		if e, ok := c.m[h]; ok && now.Before(e.exp) {
			hit[h] = e.userID
		} else {
			miss = append(miss, h)
		}
	}
	return hit, miss
}

func (c *handleCache) put(handles []string, found map[string]int64, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]handleEntry{}
	}
	if len(c.m)+len(handles) > mentionCacheMax {
		for h, e := range c.m {
			if !now.Before(e.exp) {
				delete(c.m, h)
			}
		}
		if len(c.m)+len(handles) > mentionCacheMax {
			clear(c.m)
		}
	}
	exp := now.Add(MentionCacheTTL)
	for _, h := range handles {
		c.m[h] = handleEntry{userID: found[h], exp: exp}
	}
}

// linkMentions 以 handle 目前的擁有者重新解析 views（含轉推的原文、被引用的貼文）的 @提及，整批只查詢一次 user 服務。
// user 服務無法使用時保留發文（或最後一次編輯）時存下的結果。
func (s *Service) linkMentions(ctx context.Context, views []View) {
	if s.users == nil {
		return
	}
	type target struct {
		v     *View
		spans []mentionSpan
	}
	var targets []target
	var all []string
	seen := map[string]bool{}
	var add func(v *View)
	add = func(v *View) {
		if v == nil {
			return
		}
		if spans := findMentions(v.Text); len(spans) > 0 {
			targets = append(targets, target{v, spans})
			for _, h := range distinctHandles(spans) {
				if !seen[h] {
					seen[h] = true
					all = append(all, h)
				}
			}
		} else {
			v.MentionUserIds, v.MentionRanges = nil, nil
		}
		add(v.Original)
		add(v.Quoted)
	}
	for i := range views {
		add(&views[i])
	}
	if len(all) == 0 {
		return
	}
	now := s.now()
	byHandle, miss := s.handles.get(all, now)
	if len(miss) > 0 {
		found, err := s.lookupHandles(ctx, miss)
		if err != nil {
			slog.WarnContext(ctx, "user service unavailable; using stored mentions", "err", err)
			return
		}
		s.handles.put(miss, found, now)
		for _, h := range miss {
			byHandle[h] = found[h]
		}
	}
	for _, t := range targets {
		t.v.MentionUserIds, t.v.MentionRanges, _ = linkSpans(t.spans, byHandle)
	}
}
