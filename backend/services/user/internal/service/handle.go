package service

import (
	"crypto/rand"
	"regexp"
	"strings"
)

const (
	MinHandleLen = 4
	MaxHandleLen = 15
)

var handleRe = regexp.MustCompile(`^[A-Za-z0-9_]{4,15}$`)

// reservedHandles 是不開放使用者使用的 handle（小寫）：系統路徑、品牌、容易被用來冒充官方的字。
var reservedHandles = map[string]bool{}

func init() {
	for _, h := range strings.Fields(`
		admin administrator root system support help helpdesk security
		official staff team moderator mod abuse report postmaster webmaster
		twitterlike twitter
		home explore search notifications messages settings account profile
		lists bookmarks connect requests
		login logout signin signout signup register auth oauth verify
		api www mail email null undefined anonymous everyone`) {
		reservedHandles[h] = true
	}
}

// normalizeHandle 去掉開頭的 @ 與空白。
func normalizeHandle(h string) string {
	return strings.TrimPrefix(strings.TrimSpace(h), "@")
}

// Handle 檢查結果的原因（對應 CheckHandleAvailabilityResponse.reason）。
const (
	ReasonInvalid  = "INVALID"
	ReasonReserved = "RESERVED"
	ReasonTaken    = "TAKEN"
)

// validateHandle 回傳不可用的原因；可用時回傳空字串（不檢查是否已被使用）。
func validateHandle(h string) string {
	if !handleRe.MatchString(h) {
		return ReasonInvalid
	}
	if reservedHandles[strings.ToLower(h)] || strings.HasPrefix(strings.ToLower(h), "twitterlike") {
		return ReasonReserved
	}
	return ""
}

const handleAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// randomHandle 產生預設 handle：user_ + 8 個隨機字元（共 13 字元）。
func randomHandle() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = handleAlphabet[int(b[i])%len(handleAlphabet)]
	}
	return "user_" + string(b)
}
