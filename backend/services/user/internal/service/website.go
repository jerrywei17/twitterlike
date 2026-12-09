package service

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// normalizeWebsite 檢查並正規化個人網站：空字串表示清除；沒有 scheme 時補上 https://；
// 只接受 http(s)、有主機名稱（含 .，或是 localhost 以外的網域）、不含帳密的網址。
func normalizeWebsite(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	invalid := fmt.Errorf("%w: website must be an http(s) URL of at most %d characters", ErrInvalidArgument, MaxWebsiteLen)
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	if utf8.RuneCountInString(v) > MaxWebsiteLen || hasControl(v, false) || strings.ContainsAny(v, " \t") {
		return "", invalid
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", invalid
	}
	host := u.Hostname()
	if host == "" || !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return "", invalid
	}
	return u.String(), nil
}
