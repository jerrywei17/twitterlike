// Package pagetoken 編碼游標式分頁的不透明 page_token（內容為一個正整數游標，通常是 Snowflake ID）。
//
// prefix 區分不同 API 的 token，避免拿 A 列表的 token 去查 B 列表時被誤用。
package pagetoken

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

var ErrInvalid = errors.New("invalid page_token")

func Encode(prefix string, cursor int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(prefix + strconv.FormatInt(cursor, 10)))
}

// Decode 解析 token；格式錯誤、prefix 不符或游標 <= 0 時回傳 ErrInvalid。
func Decode(prefix, token string) (int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err == nil {
		if rest, ok := strings.CutPrefix(string(b), prefix); ok {
			if v, err := strconv.ParseInt(rest, 10, 64); err == nil && v > 0 {
				return v, nil
			}
		}
	}
	return 0, ErrInvalid
}
